package chat_to_response

import (
	"io"
	"net/http"
	"reflect"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/dto"
)

func respondWithToolStream(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, toolSSE)
}

func TestChatToResponseToolChoice(t *testing.T) {
	t.Parallel()
	cases := map[string]map[string]any{
		"allowed": {"type": "allowed_tools", "mode": "required", "tools": []any{
			map[string]any{"type": "function", "name": "lookup"},
			map[string]any{"type": "custom", "name": "format_note"},
		}},
		"named_custom": {"type": "custom", "name": "format_note"},
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, false, respondWithToolStream)
			resp := f.postChat(t, name)
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				body, _ := io.ReadAll(resp.Body)
				t.Fatalf("status %d: %s", resp.StatusCode, body)
			}
			var wire struct {
				ToolChoice map[string]any `json:"tool_choice"`
			}
			if err := sonic.Unmarshal(f.capture.lastBody(t), &wire); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(wire.ToolChoice, want) {
				t.Errorf("upstream tool_choice = %#v, want %#v", wire.ToolChoice, want)
			}
		})
	}
}

func TestChatToResponseUnsupportedToolChoice(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"unsupported", "unsupported_member"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, false, respondWithToolStream)
			resp := f.postChat(t, name)
			defer func() { _ = resp.Body.Close() }()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", resp.StatusCode, body)
			}
			var failure dto.OpenAIErrorResponse
			if err := sonic.Unmarshal(body, &failure); err != nil {
				t.Fatal(err)
			}
			if failure.Error == nil || failure.Error.Param == nil || *failure.Error.Param != "tool_choice" {
				t.Fatalf("response did not identify tool_choice: %s", body)
			}
			f.capture.mu.Lock()
			defer f.capture.mu.Unlock()
			if f.capture.called != 0 {
				t.Fatalf("unsupported choice forwarded %d times", f.capture.called)
			}
		})
	}
}

func TestChatToResponseFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t, false, respondWithToolStream)
	resp := f.postChat(t, "files")
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	var wire struct {
		Input []struct {
			Content []map[string]string `json:"content"`
		} `json:"input"`
	}
	if err := sonic.Unmarshal(f.capture.lastBody(t), &wire); err != nil {
		t.Fatal(err)
	}
	want := []map[string]string{{"type": "input_text", "text": "read "}, {"type": "input_file", "file_id": "file-note"},
		{"type": "input_file", "file_data": "data:text/plain;base64,b2s=", "filename": "note.txt"}, {"type": "input_text", "text": " please"}}
	if len(wire.Input) != 1 || !reflect.DeepEqual(wire.Input[0].Content, want) {
		t.Fatalf("upstream input = %+v, want ordered text/file parts %+v", wire.Input, want)
	}
}
