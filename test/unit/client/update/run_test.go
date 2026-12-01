package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hcd233/aris-mass/internal/client/update"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

// releaseRequests 记录本地 release 服务的请求次数
type releaseRequests struct {
	head atomic.Int32
	get  atomic.Int32
}

// tarGz 将单个 aris 二进制打包为 release 资产
func tarGz(t *testing.T, binary []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	header := &tar.Header{
		Name: constant.ArisClientBinaryFileName,
		Mode: constant.ArisClientUpdateBinaryMode,
		Size: int64(len(binary)),
	}
	if err := tarWriter.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if _, err := tarWriter.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// sha256Hex 计算归档摘要
func sha256Hex(t *testing.T, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// newReleaseServer 本地 release 服务：HEAD 资产地址返回 302（Location 含 tag），GET 返回归档与摘要
func newReleaseServer(t *testing.T, latest string, archive []byte, checksum string) (*httptest.Server, *releaseRequests) {
	t.Helper()
	counts := &releaseRequests{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodHead {
			counts.head.Add(1)
			writer.Header().Set("Location", "/releases/download/"+latest+request.URL.Path)
			writer.WriteHeader(http.StatusFound)
			return
		}
		counts.get.Add(1)
		if strings.HasSuffix(request.URL.Path, constant.ArisClientReleaseChecksumSuffix) {
			_, _ = writer.Write([]byte(checksum))
			return
		}
		_, _ = writer.Write(archive)
	}))
	t.Cleanup(server.Close)
	return server, counts
}

// writeTarget 在临时目录里放置一个"当前二进制"
func writeTarget(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "aris")
	if err := os.WriteFile(path, []byte(content), constant.ArisClientUpdateBinaryMode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunReplacesBinaryWithLatestRelease(t *testing.T) {
	t.Parallel()
	newBinary := []byte("new-binary-content")
	archive := tarGz(t, newBinary)
	server, counts := newReleaseServer(t, "v0.3.0", archive, sha256Hex(t, archive))
	target := writeTarget(t, "old-binary-content")

	if err := update.Run(t.Context(), update.Options{
		Current:    "v0.2.2",
		BaseURL:    server.URL,
		BinaryPath: target,
		Out:        io.Discard,
	}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	installed, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(installed, newBinary) {
		t.Fatalf("installed binary = %q, want %q", installed, newBinary)
	}
	if counts.head.Load() != 1 || counts.get.Load() != 2 {
		t.Fatalf("requests = head %d, get %d, want head 1, get 2", counts.head.Load(), counts.get.Load())
	}
}

func TestRunSkipsDownloadWhenUpToDate(t *testing.T) {
	t.Parallel()
	archive := tarGz(t, []byte("new-binary-content"))
	server, counts := newReleaseServer(t, "v9.9.9", archive, sha256Hex(t, archive))
	target := writeTarget(t, "current-binary-content")
	var out bytes.Buffer

	if err := update.Run(t.Context(), update.Options{
		Current:    "v9.9.9",
		BaseURL:    server.URL,
		BinaryPath: target,
		Out:        &out,
	}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if counts.get.Load() != 0 {
		t.Fatalf("download requests = %d, want 0", counts.get.Load())
	}
	if !strings.Contains(out.String(), "up to date") {
		t.Fatalf("output = %q, want up-to-date notice", out.String())
	}
	installed, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(installed) != "current-binary-content" {
		t.Fatalf("binary changed to %q", installed)
	}
}

func TestRunKeepsBinaryWhenChecksumMismatch(t *testing.T) {
	t.Parallel()
	archive := tarGz(t, []byte("new-binary-content"))
	otherDigest := sha256Hex(t, []byte("other-content"))
	server, _ := newReleaseServer(t, "v9.9.9", archive, otherDigest)
	target := writeTarget(t, "current-binary-content")

	err := update.Run(t.Context(), update.Options{
		Current:    "v0.1.0",
		BaseURL:    server.URL,
		BinaryPath: target,
		Out:        io.Discard,
	})
	if err == nil {
		t.Fatal("Run() error = nil, want checksum failure")
	}
	installed, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(installed) != "current-binary-content" {
		t.Fatalf("binary changed to %q", installed)
	}
}

func TestRunKeepsBinaryWhenArchiveBroken(t *testing.T) {
	t.Parallel()
	archive := []byte("not-a-gzip-archive")
	server, _ := newReleaseServer(t, "v9.9.9", archive, sha256Hex(t, archive))
	target := writeTarget(t, "current-binary-content")

	err := update.Run(t.Context(), update.Options{
		Current:    "v0.1.0",
		BaseURL:    server.URL,
		BinaryPath: target,
		Out:        io.Discard,
	})
	if err == nil {
		t.Fatal("Run() error = nil, want archive failure")
	}
	installed, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(installed) != "current-binary-content" {
		t.Fatalf("binary changed to %q", installed)
	}
}

func TestLatestRejectsResponseWithoutRedirect(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	if _, err := update.Latest(t.Context(), server.URL, server.Client()); err == nil {
		t.Fatal("Latest() error = nil, want version resolution failure")
	}
}

func TestLatestReadsTagFromRedirect(t *testing.T) {
	t.Parallel()
	server, _ := newReleaseServer(t, "v9.9.9", nil, "")
	latest, err := update.Latest(t.Context(), server.URL, server.Client())
	if err != nil {
		t.Fatalf("Latest() error = %v", err)
	}
	if latest != "v9.9.9" {
		t.Fatalf("Latest() = %q, want v9.9.9", latest)
	}
}

func TestLatestReadsTagAfterRepositoryRedirect(t *testing.T) {
	t.Parallel()
	var assetRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case strings.HasPrefix(request.URL.Path, "/old/"):
			target := strings.Replace(request.URL.Path, "/old/", "/new/", 1)
			http.Redirect(writer, request, target, http.StatusMovedPermanently)
		case strings.HasPrefix(request.URL.Path, "/new/releases/latest/download/"):
			target := strings.Replace(request.URL.Path, "/latest/download/", "/download/v0.2.12/", 1)
			http.Redirect(writer, request, target, http.StatusFound)
		default:
			assetRequests.Add(1)
			http.Error(writer, "unexpected asset request", http.StatusInternalServerError)
		}
	}))
	t.Cleanup(server.Close)

	latest, err := update.Latest(t.Context(), server.URL+"/old/releases/latest/download", server.Client())
	if err != nil {
		t.Fatalf("Latest() error = %v", err)
	}
	if latest != "v0.2.12" {
		t.Fatalf("Latest() = %q, want v0.2.12", latest)
	}
	if got := assetRequests.Load(); got != 0 {
		t.Fatalf("versioned asset requests = %d, want 0", got)
	}
}

func TestLatestRejectsInsecureRedirectAfterRepositoryMove(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/old/") {
			target := strings.Replace(request.URL.Path, "/old/", "/new/", 1)
			http.Redirect(writer, request, target, http.StatusMovedPermanently)
			return
		}
		http.Redirect(writer, request, "http://mirror.example.invalid/releases/download/v0.2.12/aris.tar.gz", http.StatusFound)
	}))
	t.Cleanup(server.Close)

	_, err := update.Latest(t.Context(), server.URL+"/old/releases/latest/download", server.Client())
	if err == nil || !strings.Contains(err.Error(), "Refusing insecure update source") {
		t.Fatalf("Latest() error = %v, want insecure source rejection", err)
	}
}

func TestLatestRejectsPublicRedirectToLocalHTTP(t *testing.T) {
	t.Parallel()
	var localRequests atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		localRequests.Add(1)
		writer.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(local.Close)
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Hostname() == "releases.example.com" {
			return &http.Response{
				StatusCode: http.StatusMovedPermanently,
				Header:     http.Header{"Location": []string{local.URL + "/releases/latest/download/asset"}},
				Body:       http.NoBody,
				Request:    request,
			}, nil
		}
		return http.DefaultTransport.RoundTrip(request)
	})}

	_, err := update.Latest(t.Context(), "https://releases.example.com", client)
	if err == nil || !strings.Contains(err.Error(), "Refusing insecure update source") {
		t.Fatalf("Latest() error = %v, want insecure source rejection", err)
	}
	if got := localRequests.Load(); got != 0 {
		t.Fatalf("requests to local service = %d, want 0", got)
	}
}

func TestLatestRejectsInsecureURLRewrittenByClient(t *testing.T) {
	t.Parallel()
	var localRequests atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		localRequests.Add(1)
		writer.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(local.Close)
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Hostname() == "releases.example.com" {
			return &http.Response{
				StatusCode: http.StatusMovedPermanently,
				Header:     http.Header{"Location": []string{"https://mirror.example.com/releases/latest/download/asset"}},
				Body:       http.NoBody,
				Request:    request,
			}, nil
		}
		return http.DefaultTransport.RoundTrip(request)
	})}
	client.CheckRedirect = func(next *http.Request, _ []*http.Request) error {
		next.URL.Scheme = "http"
		next.URL.Host = strings.TrimPrefix(local.URL, "http://")
		return nil
	}

	_, err := update.Latest(t.Context(), "https://releases.example.com", client)
	if err == nil || !strings.Contains(err.Error(), "Refusing insecure update source") {
		t.Fatalf("Latest() error = %v, want insecure source rejection", err)
	}
	if got := localRequests.Load(); got != 0 {
		t.Fatalf("requests to local service = %d, want 0", got)
	}
}

func TestLatestReadsTagWhenClientStopsRedirect(t *testing.T) {
	t.Parallel()
	server, _ := newReleaseServer(t, "v9.9.9", nil, "")
	client := server.Client()
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}

	latest, err := update.Latest(t.Context(), server.URL, client)
	if err != nil {
		t.Fatalf("Latest() error = %v", err)
	}
	if latest != "v9.9.9" {
		t.Fatalf("Latest() = %q, want v9.9.9", latest)
	}
}

func TestLatestHonorsClientRedirectPolicy(t *testing.T) {
	t.Parallel()
	var destinationRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/old/") {
			http.Redirect(writer, request, "/new/releases/latest/download/asset", http.StatusMovedPermanently)
			return
		}
		destinationRequests.Add(1)
		writer.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}

	_, err := update.Latest(t.Context(), server.URL+"/old/releases/latest/download", client)
	if err == nil {
		t.Fatal("Latest() error = nil, want version resolution failure")
	}
	if got := destinationRequests.Load(); got != 0 {
		t.Fatalf("requests to forbidden redirect = %d, want 0", got)
	}
}

func TestLatestRejectsRedirectLoop(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, request.URL.Path, http.StatusMovedPermanently)
	}))
	t.Cleanup(server.Close)

	_, err := update.Latest(t.Context(), server.URL+"/releases/latest/download", server.Client())
	if err == nil || !strings.Contains(err.Error(), "Too many redirects") {
		t.Fatalf("Latest() error = %v, want redirect limit rejection", err)
	}
}

// zeroReader 生成无限零字节：用于构造解包后超大、但 gzip 后极小的归档。
type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// oversizedTarGz 构造一个成员名正确、但解包体积超过上限的归档。
// gzip 对全零压缩比极高，归档本身远小于下载上限，能穿过 downloadAsset 的检查。
func oversizedTarGz(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	size := int64(constant.ArisClientUpdateMaxArchiveBytes) + 1
	if err := tarWriter.WriteHeader(&tar.Header{
		Name: constant.ArisClientBinaryFileName,
		Mode: constant.ArisClientUpdateBinaryMode,
		Size: size,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(tarWriter, zeroReader{}, size); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if int64(buffer.Len()) >= constant.ArisClientUpdateMaxArchiveBytes {
		t.Fatalf("fixture archive = %d bytes, want < %d", buffer.Len(), constant.ArisClientUpdateMaxArchiveBytes)
	}
	return buffer.Bytes()
}

// TestRunRejectsOversizedBinaryMember 解包成员的体积上限必须显式拒绝，
// 不能让 LimitReader 静默截断后安装一个残缺二进制。
func TestRunRejectsOversizedBinaryMember(t *testing.T) {
	t.Parallel()
	archive := oversizedTarGz(t)
	server, _ := newReleaseServer(t, "v9.9.9", archive, sha256Hex(t, archive))
	target := writeTarget(t, "current-binary-content")

	err := update.Run(t.Context(), update.Options{
		Current:    "v0.1.0",
		BaseURL:    server.URL,
		BinaryPath: target,
		Out:        io.Discard,
	})
	if err == nil {
		t.Fatal("Run() error = nil, want oversized member rejection")
	}
	installed, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(installed) != "current-binary-content" {
		t.Fatalf("binary changed to %q, want unchanged", installed)
	}
}
