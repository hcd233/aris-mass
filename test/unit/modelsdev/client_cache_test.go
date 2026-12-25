package modelsdev

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
	"github.com/redis/go-redis/v9"
)

func TestV2CacheBoundary(t *testing.T) {
	t.Parallel()
	const limit = 32 << 20
	for _, extra := range []int{0, 1} {
		doc := fixture(t, "client_v2")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Encoding", "gzip")
			z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
			defer z.Close()
			_, _ = z.Write(doc)
			_, _ = io.CopyN(z, strings.NewReader(strings.Repeat(" ", limit+extra-len(doc))), int64(limit+extra-len(doc)))
		}))
		c := modelsdev.NewClient(srv.Client(), nil)
		c.Source = srv.URL
		_, ok, err := c.Describe(t.Context(), "gemini-2.5-pro")
		srv.Close()
		if ok != (extra == 0) || (err != nil) != (extra == 1) {
			t.Errorf("extra=%d hit=%v err=%v", extra, ok, err)
		}
	}
}

func TestV2SingleFetch(t *testing.T) {
	t.Parallel()
	mr := miniredis.RunT(t)
	const old = "pricing:modelsdev:doc"
	const current = "pricing:modelsdev:v2:doc"
	legacy := `{"x":{"models":{"m":{"cost":{"input":2}}}}}`
	if err := mr.Set(old, legacy); err != nil {
		t.Fatal(err)
	}
	if err := mr.Set(current, legacy); err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	body := string(fixture(t, "client_v2"))
	srv, hits := countingServer(t, func(int32) string { return body })
	client := func() *modelsdev.Client { c := modelsdev.NewClient(srv.Client(), rdb); c.Source = srv.URL; return c }
	c := client()
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			<-start
			s, ok, err := c.Describe(t.Context(), "gemini-2.5-pro")
			if err != nil || !ok || s.SourceProvider != "google" {
				t.Errorf("lookup: %v %v", ok, err)
			}
		})
	}
	close(start)
	wg.Wait()
	if _, ok, err := client().Describe(t.Context(), "other"); err != nil || !ok || hits.Load() != 1 {
		t.Fatalf("hits=%d, ok=%v err=%v", hits.Load(), ok, err)
	}
	if got, _ := mr.Get(old); got != legacy || mr.TTL(current) != 24*time.Hour {
		t.Error("wrong cache namespace or expiry")
	}
}
