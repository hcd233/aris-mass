package transport_test

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

func TestChatDoneReleasesOpenStream(t *testing.T) { //nolint:paralleltest // modifies global config
	setSubscriptionGuardConfig(t, 1, time.Second)
	guard := transport.NewEndpointGuard(nil)
	lease, err := guard.Allow(t.Context(), subscriptionEndpoint("https://example.invalid", 7))
	if err != nil {
		t.Fatal(err)
	}
	reader, writer := io.Pipe()
	defer writer.Close()
	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), guard)
	result := make(chan error, 1)
	go func() {
		_, err := proxy.ReadChatCompletionStream(t.Context(), guard.BindLease(reader, lease, true), func(*dto.OpenAIChatCompletionChunk) error { return nil })
		result <- err
	}()
	if _, err := io.WriteString(writer, `data: {"choices":[{"index":0,"delta":{"content":"ok"}}]}`+"\n\ndata: [DONE]\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil || guard.InFlight(7) != 0 {
			t.Fatalf("stream err=%v active=%d", err, guard.InFlight(7))
		}
	case <-time.After(time.Second):
		t.Fatal("reader waited for upstream to close after done")
	}
}

func TestChatCompatibilityRequiresAllFinishes(t *testing.T) {
	t.Parallel()
	const partial = `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"},{"index":1,"delta":{"content":"x"}}]}` + "\n\n"
	const end = `data:{"choices":[{"index":1,"finish_reason":"length"}]}`
	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	for _, suffix := range []string{"", end} {
		_, err := proxy.ReadChatCompletionStream(t.Context(), io.NopCloser(strings.NewReader(partial+suffix)), func(*dto.OpenAIChatCompletionChunk) error { return nil })
		if suffix == "" && !errors.Is(err, io.ErrUnexpectedEOF) || suffix != "" && err != nil {
			t.Errorf("suffix=%q err=%v", suffix, err)
		}
	}
}
