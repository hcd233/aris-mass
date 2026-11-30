package ui

import (
	"bytes"
	"context"
	"errors"
	"testing"

	clientui "github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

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
