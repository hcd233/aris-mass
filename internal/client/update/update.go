package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/client/executable"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Options aris update 运行参数；In/Out/BaseURL/BinaryPath/HTTPClient 为空时使用默认实现
type Options struct {
	Current    string
	In         io.Reader
	Out        io.Writer
	BaseURL    string
	BinaryPath string
	HTTPClient *http.Client
}

// Run 将当前 aris 二进制更新到最新 release；已是最新时只提示不下载
func Run(ctx context.Context, opts Options) error {
	in := opts.In
	if in == nil {
		in = os.Stdin
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	base, err := resolveBaseURL(opts.BaseURL)
	if err != nil {
		return err
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = newHTTPClient(arisClientUpdateDownloadTimeout)
	}

	// 显式更新命令容忍慢网络：探测预算与下载预算同量级，使用中检查才用 1.5s
	probeCtx, cancelProbe := context.WithTimeout(ctx, arisClientUpdateProbeTimeout)
	defer cancelProbe()

	latest, err := Latest(probeCtx, base, hc)
	if err != nil {
		return err
	}
	if IsUpToDate(latest, opts.Current) {
		_, err = fmt.Fprintf(out, arisClientUpdateUpToDateFormat+"\n", opts.Current)
		return err
	}

	// 先探测目标目录可写再下载：否则系统级安装（/usr/local/bin 等）会白等一次 64MB 下载，
	// 最后才在 CreateTemp 处报 permission denied。
	targetPath := opts.BinaryPath
	if targetPath == "" {
		targetPath, err = executable.Path()
		if err != nil {
			return err
		}
	}
	if err := ensureWritableDir(filepath.Dir(targetPath)); err != nil {
		return err
	}

	var binary []byte
	title := fmt.Sprintf(arisClientUpdateDownloadingFormat, latest)
	err = ui.RunWithProgress(
		ctx,
		in,
		out,
		title,
		func(ctx context.Context, report func(int64, int64)) error {
			archive, downloadErr := downloadAsset(ctx, base, hc, report)
			if downloadErr != nil {
				return downloadErr
			}
			if verifyErr := verifyChecksum(ctx, base, hc, archive); verifyErr != nil {
				return verifyErr
			}
			binary, downloadErr = extractBinary(archive)
			return downloadErr
		},
	)
	if err != nil {
		return err
	}

	if err := atomicfile.Write(targetPath, binary, constant.ArisClientUpdateBinaryMode); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, arisClientUpdateDoneFormat+"\n", opts.Current, latest, targetPath)
	return err
}

// Latest 解析最新 release tag：HEAD 资产地址，逐跳查找包含版本号的重定向地址。
// 超时由调用方通过 ctx 控制（使用中检查 1.5s，aris update 30s）。
func Latest(ctx context.Context, base string, hc *http.Client) (string, error) {
	asset, err := assetName()
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, base+"/"+asset, http.NoBody)
	if err != nil {
		return "", ierr.Wrap(ierr.ErrBadRequest, err, "create latest release request")
	}
	var tag string
	client := *hc
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= arisClientUpdateMaxRedirects {
			return ierr.New(ierr.ErrValidation, arisClientUpdateTooManyRedirectsMessage)
		}
		validateRedirect := func() error {
			if via[len(via)-1].URL.Scheme == constant.ArisClientSchemeHTTPS && next.URL.Scheme != constant.ArisClientSchemeHTTPS {
				return ierr.Newf(ierr.ErrValidation, constant.ArisClientUpdateInsecureSourceFormat, next.URL.Scheme+"://"+next.URL.Host)
			}
			return validateBaseURL(next.URL.Scheme + "://" + next.URL.Host)
		}
		if err := validateRedirect(); err != nil {
			return err
		}
		var redirectErr error
		if hc.CheckRedirect != nil {
			redirectErr = hc.CheckRedirect(next, via)
			if redirectErr != nil && !errors.Is(redirectErr, http.ErrUseLastResponse) {
				return redirectErr
			}
			if err := validateRedirect(); err != nil {
				return err
			}
		}
		candidate := tagFromURL(next.URL)
		if _, ok := parseVersion(candidate); ok {
			tag = candidate
			return http.ErrUseLastResponse
		}
		return redirectErr
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", ierr.Wrap(ierr.ErrProxySend, err, "request latest release")
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // best-effort close

	if tag == "" {
		return "", ierr.New(ierr.ErrValidation, arisClientUpdateVersionUnknownMessage)
	}
	return tag, nil
}

// assetName 当前平台对应的 release 资产名；不支持的平台返回错误
func assetName() (string, error) {
	switch runtime.GOOS {
	case arisClientOSDarwin, arisClientOSLinux:
	default:
		return "", ierr.Newf(ierr.ErrValidation, arisClientUpdateUnsupportedPlatformFormat, runtime.GOOS, runtime.GOARCH)
	}
	switch runtime.GOARCH {
	case arisClientArchAMD64, arisClientArchARM64:
	default:
		return "", ierr.Newf(ierr.ErrValidation, arisClientUpdateUnsupportedPlatformFormat, runtime.GOOS, runtime.GOARCH)
	}
	return fmt.Sprintf(constant.ArisClientReleaseAssetFormat, runtime.GOOS, runtime.GOARCH), nil
}

// tagFromURL 从 releases/download/<tag>/<asset> 形式的地址中取出版本 tag
func tagFromURL(target *url.URL) string {
	if target == nil {
		return ""
	}
	segments := strings.Split(target.Path, "/")
	index := slices.Index(segments, arisClientReleaseDownloadSegment)
	if index < 0 || index+1 >= len(segments) {
		return ""
	}
	return segments[index+1]
}

// downloadAsset 下载当前平台的 release 归档
func downloadAsset(ctx context.Context, base string, hc *http.Client, report func(int64, int64)) ([]byte, error) {
	asset, err := assetName()
	if err != nil {
		return nil, err
	}
	return getBody(ctx, hc, base+"/"+asset, report)
}

// verifyChecksum 下载 .sha256 并比对归档摘要
func verifyChecksum(ctx context.Context, base string, hc *http.Client, archive []byte) error {
	asset, err := assetName()
	if err != nil {
		return err
	}
	checksumURL := base + "/" + asset + constant.ArisClientReleaseChecksumSuffix
	data, err := getBody(ctx, hc, checksumURL, nil)
	if err != nil {
		return err
	}
	expected, err := parseChecksum(string(data), asset)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(archive)
	if !strings.EqualFold(expected, hex.EncodeToString(sum[:])) {
		return ierr.New(ierr.ErrValidation, arisClientUpdateChecksumMessage)
	}
	return nil
}

// parseChecksum 解析 sha256 文件：必须恰好一行有效摘要，摘要是 64 位 hex。
// sha256sum 两列格式的第二列允许带目录（发布产物形如 `build/client/aris-darwin-arm64.tar.gz`），
// 只取 basename 与当前资产名比对；口径与 install_aris_client.sh.tmpl 一致（脚本直接取首列）。
func parseChecksum(content, asset string) (string, error) {
	invalid := func() (string, error) {
		return "", ierr.New(ierr.ErrValidation, arisClientUpdateChecksumFormatMessage)
	}
	digest := ""
	for line := range strings.SplitSeq(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if digest != "" ||
			len(fields) > 2 ||
			len(fields[0]) != sha256.Size*2 ||
			len(fields) == 2 && path.Base(strings.TrimPrefix(fields[1], "*")) != asset {
			return invalid()
		}
		if _, decodeErr := hex.DecodeString(fields[0]); decodeErr != nil {
			return invalid()
		}
		digest = fields[0]
	}
	if digest == "" {
		return invalid()
	}
	return digest, nil
}

// getBody 发起 GET 并读取响应体，不为校验文件单独展示进度。
func getBody(ctx context.Context, hc *http.Client, target string, report func(int64, int64)) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrBadRequest, err, "create release asset request")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrProxySend, err, "download release asset")
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // best-effort close
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, ierr.Newf(ierr.ErrProxySend, arisClientUpdateAssetStatusFormat, target, resp.StatusCode)
	}
	const maxBytes = constant.ArisClientUpdateMaxArchiveBytes
	// 多读 1 字节用于区分「恰好等于上限」与「超过上限被截断」。
	body := io.LimitReader(resp.Body, maxBytes+1)
	total := resp.ContentLength
	showProgress := report != nil && total > 0
	if showProgress {
		report(0, total)
		body = &progressReader{Reader: body, total: total, report: report}
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrProxySend, err, "read release asset")
	}
	if int64(len(data)) > maxBytes {
		return nil, ierr.Newf(ierr.ErrProxySend, arisClientUpdateArchiveTooLargeFormat, maxBytes)
	}
	if showProgress {
		report(int64(len(data)), total)
	}
	return data, nil
}

type progressReader struct {
	io.Reader
	total    int64
	received int64
	report   func(int64, int64)
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.received += int64(n)
	// 读完且确认未超出上限后才报告 100%，避免失败的下载显示完成。
	if n > 0 && r.received < r.total {
		r.report(r.received, r.total)
	}
	return n, err
}

// extractBinary 从 tar.gz 归档中取出 aris 二进制
func extractBinary(archive []byte) ([]byte, error) {
	gzipReader, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrValidation, err, "open release archive")
	}
	defer func() { _ = gzipReader.Close() }() //nolint:errcheck // best-effort close

	tarReader := tar.NewReader(gzipReader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, ierr.Wrap(ierr.ErrValidation, err, "read release archive")
		}
		if header.Name != constant.ArisClientBinaryFileName {
			continue
		}
		// 多读 1 字节：LimitReader 达到上限不会报错，超限必须显式拒绝，
		// 否则压缩比高的归档可以解出超过上限的二进制并被静默截断安装。
		binary, err := io.ReadAll(io.LimitReader(tarReader, constant.ArisClientUpdateMaxArchiveBytes+1))
		if err != nil {
			return nil, ierr.Wrap(ierr.ErrValidation, err, "extract aris binary")
		}
		if int64(len(binary)) > constant.ArisClientUpdateMaxArchiveBytes {
			return nil, ierr.Newf(ierr.ErrValidation, arisClientUpdateBinaryTooLargeFormat, constant.ArisClientUpdateMaxArchiveBytes)
		}
		return binary, nil
	}
	return nil, ierr.New(ierr.ErrValidation, arisClientUpdateArchiveMemberMessage)
}

// ensureWritableDir 预检目标目录可写：创建并删除一个临时探针文件，失败即提前返回。
func ensureWritableDir(dir string) error {
	probe, err := os.CreateTemp(dir, arisClientUpdateProbePattern)
	if err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, "target directory is not writable")
	}
	name := probe.Name()
	_ = probe.Close()   //nolint:errcheck // probe 只用于探测可写性
	_ = os.Remove(name) //nolint:errcheck // best-effort cleanup
	return nil
}

// resolveBaseURL 解析更新源并校验：显式参数 > ARIS_UPDATE_BASE_URL > 内置默认
func resolveBaseURL(base string) (string, error) {
	if base == "" {
		base = strings.TrimSpace(os.Getenv(constant.ArisClientUpdateBaseURLEnv))
	}
	if base == "" {
		base = arisClientReleaseBaseURL
	}
	resolved := strings.TrimRight(base, "/")
	if err := validateBaseURL(resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

// validateBaseURL 校验更新源：必须 https；http 只允许 loopback（本地镜像与测试），
// 否则等于用明文下发可执行文件。
func validateBaseURL(base string) error {
	parsed, err := url.Parse(base)
	if err != nil {
		return ierr.Wrap(ierr.ErrValidation, err, "parse update base url")
	}
	if parsed.Host == "" {
		return ierr.Newf(ierr.ErrValidation, constant.ArisClientUpdateInsecureSourceFormat, base)
	}
	if parsed.Scheme == constant.ArisClientSchemeHTTPS {
		return nil
	}
	ip := net.ParseIP(parsed.Hostname())
	if parsed.Hostname() == arisClientLoopbackHost || (ip != nil && ip.IsLoopback()) {
		return nil
	}
	return ierr.Newf(ierr.ErrValidation, constant.ArisClientUpdateInsecureSourceFormat, base)
}

// newHTTPClient 构造自更新 HTTP client：限制重定向跳数，且每一跳都必须通过更新源校验，
// 挡掉 https→http 降级与跨源明文跳转（归档与校验文件同源下载，静默跟随重定向会一起被换掉）。
func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= arisClientUpdateMaxRedirects {
				return ierr.New(ierr.ErrValidation, arisClientUpdateTooManyRedirectsMessage)
			}
			return validateBaseURL(req.URL.Scheme + "://" + req.URL.Host)
		},
	}
}
