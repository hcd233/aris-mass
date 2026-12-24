package clientcmd_e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestInteractiveModelExport(t *testing.T) {
	t.Parallel()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 required for PTY test")
	}
	binary := buildClient(t, projectRoot(t), "")
	home := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/cli/v1/model/list" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, "fixtures/export_models.json")
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "fixtures/export_pty.py", binary, server.URL)
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "MINIMAX_DATA_DIR=" + filepath.Join(home, "profile"), "MAVIS_DATA_DIR=" + filepath.Join(home, "legacy"), "ARIS_NO_UPDATE_CHECK=1", "TERM=screen-256color", "NO_COLOR=1", "LANG=en_US.UTF-8"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("PTY export: %v\n%s", err, out)
	}
}
