package modelsdev

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
)

type blockedCatalog struct {
	release chan struct{}
	calls   atomic.Int32
	body    []byte
}

func (c *blockedCatalog) RoundTrip(req *http.Request) (*http.Response, error) {
	n := c.calls.Add(1)
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-c.release:
	}
	if n == 1 {
		return nil, io.ErrUnexpectedEOF
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(c.body))}, nil
}

func TestCatalogSharedLoadCancellation(t *testing.T) {
	t.Parallel()
	body := fixture(t, "client_v2")
	synctest.Test(t, func(t *testing.T) {
		source := &blockedCatalog{release: make(chan struct{}), body: body}
		c := modelsdev.NewClient(&http.Client{Transport: source}, nil)
		lookup := func(ctx context.Context) <-chan error {
			result := make(chan error, 1)
			go func() { _, _, err := c.Describe(ctx, "gemini-2.5-pro"); result <- err }()
			synctest.Wait()
			return result
		}
		ctx, cancel := context.WithCancel(t.Context())
		first := lookup(ctx)
		second := lookup(t.Context())
		third := lookup(t.Context())
		waiting := lookup(ctx)
		cancel()
		synctest.Wait()
		for _, ch := range []<-chan error{first, waiting} {
			select {
			case err := <-ch:
				if !errors.Is(err, context.Canceled) {
					t.Errorf("cancel: %v", err)
				}
			default:
				t.Error("canceled lookup blocked")
			}
		}
		close(source.release)
		for _, ch := range []<-chan error{second, third} {
			if err := <-ch; err == nil {
				t.Error("expected shared load failure")
			}
		}
		if n := source.calls.Load(); n != 1 {
			t.Errorf("failed fetches=%d", n)
		}
		if _, ok, err := c.Describe(t.Context(), "gemini-2.5-pro"); err != nil || !ok || source.calls.Load() != 2 {
			t.Errorf("retry ok=%v err=%v calls=%d", ok, err, source.calls.Load())
		}
	})
}
