package clientcmd_e2e

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

// releaseArchive 将二进制打包为 release 资产并返回归档与摘要
func releaseArchive(t *testing.T, binary []byte) (archive []byte, checksum string) {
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
	archive = buffer.Bytes()
	sum := sha256.Sum256(archive)
	return archive, hex.EncodeToString(sum[:])
}

// newReleaseServer 本地 release 服务：HEAD 资产地址返回 302（Location 含 tag），GET 返回归档与摘要
func newReleaseServer(t *testing.T, latest string, archive []byte, checksum string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodHead {
			writer.Header().Set("Location", "/releases/download/"+latest+request.URL.Path)
			writer.WriteHeader(http.StatusFound)
			return
		}
		if strings.HasSuffix(request.URL.Path, constant.ArisClientReleaseChecksumSuffix) {
			_, _ = writer.Write([]byte(checksum))
			return
		}
		_, _ = writer.Write(archive)
	}))
	t.Cleanup(server.Close)
	return server
}

// runClient 以指定更新源执行 aris 子命令，返回 stdout+stderr 与错误
func runClient(t *testing.T, binary, baseURL string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binary, args...)
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "ARIS_LANG=en", constant.ArisClientUpdateBaseURLEnv+"="+baseURL)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func TestUpdateCommand_InstallsLatestRelease(t *testing.T) {
	t.Parallel()
	root := projectRoot(t)
	binary := buildClient(t, root, "-X main.version=v0.1.0")
	newBinary, err := os.ReadFile(buildClient(t, root, "-X main.version=v9.9.9"))
	if err != nil {
		t.Fatal(err)
	}
	archive, checksum := releaseArchive(t, newBinary)
	// 线上产物由 `sha256sum build/client/aris-*.tar.gz` 生成，摘要文件第二列带目录前缀：
	// 按真实格式回放，避免再次退化成只认裸文件名。
	asset := fmt.Sprintf(constant.ArisClientReleaseAssetFormat, runtime.GOOS, runtime.GOARCH)
	server := newReleaseServer(t, "v9.9.9", archive, checksum+"  build/client/"+asset)
	movedRepository := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		// 旧仓库迁移时，GitHub 先重定向到新仓库的 latest/download 地址。
		http.Redirect(writer, request, server.URL+"/releases/latest/download/"+strings.TrimPrefix(request.URL.Path, "/"), http.StatusMovedPermanently)
	}))
	t.Cleanup(movedRepository.Close)

	output, err := runClient(t, binary, movedRepository.URL, constant.ArisClientCommandUpdate)
	if err != nil {
		t.Fatalf("aris update: %v\n%s", err, output)
	}
	if !strings.Contains(output, "v9.9.9") {
		t.Fatalf("aris update output = %q, want new version", output)
	}
	if strings.Contains(output, "Downloading") || strings.Contains(output, "\x1b") {
		t.Fatalf("non-terminal update printed interactive progress: %q", output)
	}

	versionOutput, err := runClient(t, binary, server.URL, constant.ArisClientCommandVersion)
	if err != nil {
		t.Fatalf("aris version: %v\n%s", err, versionOutput)
	}
	if got := strings.TrimSpace(versionOutput); got != "v9.9.9" {
		t.Fatalf("aris version = %q, want v9.9.9", got)
	}

	// 安装后的权限位是实现契约（同目录临时文件 0700 + rename），必须固定住
	info, err := os.Stat(binary)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != constant.ArisClientUpdateBinaryMode {
		t.Fatalf("installed binary mode = %v, want %v", perm, constant.ArisClientUpdateBinaryMode)
	}
}

func TestUpdateCommand_DownloadInTerminal(t *testing.T) {
	t.Parallel()
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script is required to run aris in a pseudo-terminal")
	}
	const command = `stty cols 80 rows 24; printf '%s\n' "$$" > "$ARIS_TEST_PID"; exec "$ARIS_TEST_BINARY" update`
	args := []string{"-q", os.DevNull, "/bin/sh", "-c", command}
	if runtime.GOOS == "linux" {
		args = []string{"-q", "-c", command, os.DevNull}
	}

	const replacement = "new aris binary"
	archive, checksum := releaseArchive(t, []byte(replacement))
	cases := []struct {
		name      string
		marker    string
		hasLength bool
		terminate bool
	}{
		{name: "with content length", marker: "]  50%", hasLength: true},
		{name: "without content length", marker: "Downloading aris"},
		{name: "terminated mid-download", marker: "]  50%", hasLength: true, terminate: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			binary := buildClient(t, projectRoot(t), "-X main.version=v0.1.0")
			pidFile := filepath.Join(t.TempDir(), "aris.pid")
			seen := make(chan struct{})
			releaseRest := seen
			if tc.terminate {
				releaseRest = nil
			}
			server := newStreamingReleaseServer(t, archive, checksum, tc.hasLength, releaseRest)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, script, args...)
			cmd.Env = append(
				os.Environ(),
				"SHELL=/bin/sh",
				"HOME="+t.TempDir(),
				"ARIS_LANG=en",
				"TERM=screen-256color", // 伪终端不应答背景色探测，避免等到超时。
				"ARIS_TEST_PID="+pidFile,
				"ARIS_TEST_BINARY="+binary,
				constant.ArisClientUpdateBaseURLEnv+"="+server.URL,
			)
			out := &progressOutput{marker: tc.marker, seen: seen}
			cmd.Stdout, cmd.Stderr = out, out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var signalErr error
			if tc.terminate {
				select {
				case <-seen:
					signalErr = terminateClient(pidFile)
				case <-ctx.Done():
					signalErr = ctx.Err()
				}
				if signalErr != nil {
					cancel()
				}
			}
			err := cmd.Wait()
			output := out.buffer.String()
			if signalErr != nil {
				t.Fatalf("terminate aris: %v; output: %.240q", signalErr, output)
			}
			select {
			case <-seen:
			default:
				t.Fatalf("did not display %q mid-download: %.240q", tc.marker, output)
			}
			if tc.terminate {
				version, versionErr := runClient(t, binary, server.URL, constant.ArisClientCommandVersion)
				if versionErr != nil || strings.TrimSpace(version) != "v0.1.0" {
					t.Fatalf("original executable lost after SIGTERM: version=%q error=%v output=%q", version, versionErr, output)
				}
				if strings.Contains(output, "Updated aris") {
					t.Fatalf("terminated update reported success: %q", output)
				}
				return
			}
			if err != nil {
				t.Fatalf("aris update: %v\n%s", err, output)
			}
			if tc.hasLength && !strings.Contains(output, "] 100%") {
				t.Fatalf("missing completed download: %q", output)
			}
			if !tc.hasLength && strings.Contains(output, "%") {
				t.Fatalf("download with unknown size displayed a percentage: %q", output)
			}
			installed, readErr := os.ReadFile(binary)
			if readErr != nil || string(installed) != replacement {
				t.Fatalf("release binary was not installed: read error=%v output=%q", readErr, output)
			}
		})
	}
}

func terminateClient(pidFile string) error {
	data, err := os.ReadFile(pidFile)
	if err != nil {
		return err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return err
	}
	return syscall.Kill(pid, syscall.SIGTERM)
}

func newStreamingReleaseServer(t *testing.T, archive []byte, checksum string, hasLength bool, seen <-chan struct{}) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead:
			w.Header().Set("Location", "/releases/download/v9.9.9"+r.URL.Path)
			w.WriteHeader(http.StatusFound)
		case strings.HasSuffix(r.URL.Path, constant.ArisClientReleaseChecksumSuffix):
			_, _ = w.Write([]byte(checksum))
		default:
			if hasLength {
				w.Header().Set("Content-Length", strconv.Itoa(len(archive)))
			}
			half := (len(archive) + 1) / 2
			_, _ = w.Write(archive[:half])
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
				return
			}
			// Hold back the rest until the terminal paints the intermediate state.
			select {
			case <-seen:
				_, _ = w.Write(archive[half:])
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}
	}))
	t.Cleanup(server.Close)
	return server
}

type progressOutput struct {
	buffer bytes.Buffer
	marker string
	seen   chan struct{}
}

func (o *progressOutput) Write(data []byte) (int, error) {
	n, err := o.buffer.Write(data)
	if o.seen != nil && strings.Contains(o.buffer.String(), o.marker) {
		close(o.seen)
		o.seen = nil
	}
	return n, err
}

func TestUpdateCommand_KeepsBinaryOnChecksumMismatch(t *testing.T) {
	t.Parallel()
	root := projectRoot(t)
	binary := buildClient(t, root, "-X main.version=v0.1.0")
	brokenArchive, _ := releaseArchive(t, []byte("broken-binary-content"))
	server := newReleaseServer(t, "v9.9.9", brokenArchive, strings.Repeat("0", sha256.Size*2))

	output, err := runClient(t, binary, server.URL, constant.ArisClientCommandUpdate)
	if err == nil {
		t.Fatalf("aris update should fail on checksum mismatch, output = %q", output)
	}

	versionOutput, err := runClient(t, binary, server.URL, constant.ArisClientCommandVersion)
	if err != nil {
		t.Fatalf("aris version: %v\n%s", err, versionOutput)
	}
	if got := strings.TrimSpace(versionOutput); got != "v0.1.0" {
		t.Fatalf("aris version = %q, want unchanged v0.1.0", got)
	}
}
