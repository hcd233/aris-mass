package ui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	clientui "github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func TestRunCommitHonorsCancellationBoundary(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "settings")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := clientui.RunCommit(ctx, func() error {
		return os.WriteFile(path, []byte("unexpected"), 0o600)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("already canceled commit = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled commit changed destination: %v", err)
	}

	ctx, cancel = context.WithCancel(t.Context())
	err = clientui.RunCommit(ctx, func() error {
		cancel()
		return os.WriteFile(path, []byte("committed"), 0o600)
	})
	if err != nil {
		t.Fatalf("commit reported failure after writing: %v", err)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "committed" {
		t.Fatalf("committed file = %q, err = %v", content, err)
	}
}

func TestRunCommitInterruptDuringWrite(t *testing.T) {
	t.Parallel()
	if !canInterruptCurrentThread {
		t.Skip("仅 Linux 能把 SIGINT 同步投递给当前线程，其他平台无法确定性复现提交中途中断")
	}
	const child = "ARIS_TEST_COMMIT_CHILD"
	const filename = "settings"
	if os.Getenv(child) == "1" {
		if err := clientui.RunCommit(t.Context(), func() error {
			if err := interruptCurrentThread(); err != nil {
				return err
			}
			return os.WriteFile(filename, []byte("complete"), 0o600)
		}); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	path := filepath.Join(dir, filename)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestRunCommitInterruptDuringWrite$") // #nosec G204 -- 仅重新启动 os.Executable 返回的本测试程序，参数为固定的用例名。
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), child+"=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("interrupt terminated commit: %v, output: %s", err, output)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "complete" {
		t.Fatalf("committed file = %q, err = %v", data, err)
	}
}

func TestRunCommitReturnsWriteFailure(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	missing := filepath.Join(t.TempDir(), "missing", "settings")
	err := clientui.RunCommit(ctx, func() error {
		cancel()
		return os.WriteFile(missing, []byte("settings"), 0o600)
	})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("commit masked write error: %v", err)
	}
}

func TestRunWithSpinnerNonTTYRunsAction(t *testing.T) {
	t.Parallel()
	ran := false
	var out bytes.Buffer
	err := clientui.RunWithSpinner(t.Context(), nil, &out, "working...", func(context.Context) error {
		ran = true
		return nil
	})
	if err != nil {
		t.Fatalf("RunWithSpinner error: %v", err)
	}
	if !ran {
		t.Fatal("action was not executed")
	}
}

func TestRunWithSpinnerNonTTYPropagatesError(t *testing.T) {
	t.Parallel()
	wantErr := ierr.New(ierr.ErrValidation, "boom")
	var out bytes.Buffer
	err := clientui.RunWithSpinner(t.Context(), nil, &out, "working...", func(context.Context) error {
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("RunWithSpinner error = %v, want %v", err, wantErr)
	}
}

func TestRunWithSpinnerConvertsPanicToError(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	err := clientui.RunWithSpinner(t.Context(), nil, &out, "working...", func(context.Context) error {
		panic("boom")
	})
	if !errors.Is(err, ierr.ErrInternal) {
		t.Fatalf("RunWithSpinner error = %v, want ErrInternal from recovered panic", err)
	}
}

func TestRunWithSpinnerPassesContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out bytes.Buffer
	err := clientui.RunWithSpinner(ctx, nil, &out, "working...", func(actionCtx context.Context) error {
		return actionCtx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RunWithSpinner error = %v, want context.Canceled from caller ctx", err)
	}
}

func TestRunWithSpinnerHidesPanicDetails(t *testing.T) {
	t.Parallel()
	err := clientui.RunWithSpinner(t.Context(), nil, &bytes.Buffer{}, "working", func(context.Context) error {
		panic("private detail")
	})
	if err == nil || strings.Contains(err.Error(), "private") {
		t.Fatalf("unsafe panic output: %v", err)
	}
}
