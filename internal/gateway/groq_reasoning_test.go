package gateway

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// groqRefusesReasoningContent answers as Groq did for openai/gpt-oss-120b
// on 2026-12-26: a Chat history whose assistant message carries
// reasoning_content is refused, naming the message and the property.
func groqRefusesReasoningContent(body []byte) (int, string) {
	var q struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	json.Unmarshal(body, &q)
	for i, m := range q.Messages {
		if raw := m["reasoning_content"]; len(raw) > 0 && string(raw) != "null" {
			return 400, fmt.Sprintf(`{"error":{"message":"'messages.%d' : for 'role:assistant' the following must be satisfied[('messages.%d' : property 'reasoning_content' is unsupported)]","type":"invalid_request_error"}}`, i, i)
		}
	}
	return 0, ""
}

// A relayed Chat turn whose history carries another model's
// reasoning_content, refused by Groq in its JSON-schema wording, is asked
// once more without it; later turns go without it at once.
func TestGroqReasoningContentRefusedAskedAgain(t *testing.T) {
	f := &fake{t: t, reply: chatWholeOK, ctype: "application/json", refuse: groqRefusesReasoningContent}
	setup(t, provider.Chat, f)
	srv := New()
	req := `{"model":"m1","stream":false,"messages":[` +
		`{"role":"user","content":"hi"},` +
		`{"role":"assistant","content":"hello","reasoning_content":"thinking"},` +
		`{"role":"user","content":"again"}]}`
	for i, want := range []int{2, 1} {
		calls := f.calls
		code, body := postTo(t, srv, "/v1/chat/completions", req)
		if code != 200 {
			t.Fatalf("ask %d: %d %s", i, code, body)
		}
		if n := f.calls - calls; n != want {
			t.Errorf("ask %d: %d upstream calls, want %d", i, n, want)
		}
		ms := sentMessages(t, f.got)
		sameJSON(t, ms[1], `{"role":"assistant","content":"hello"}`)
		sameJSON(t, ms[2], `{"role":"user","content":"again"}`)
	}
}

// The Groq wording is read as a refusal of only a thinking field the
// messages carry; a DeepSeek ask for its reasoning back is not one.
func TestGroqReasoningRefusalRead(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"hello","reasoning_content":"thinking"}]}`)
	for _, c := range []struct {
		msg  string
		body []byte
		want []string
	}{
		{`{"error":{"message":"'messages.2' : for 'role:assistant' the following must be satisfied[('messages.2' : property 'reasoning_content' is unsupported)]","type":"invalid_request_error"}}`, body, []string{"reasoning_content"}},
		{`{"error":{"message":"'messages.2' : for 'role:assistant' the following must be satisfied[('messages.2' : property 'reasoning_content' is unsupported)]"}}`, []byte(`{"messages":[{"role":"user","content":"hi"}]}`), nil},
		{`{"error":{"message":"The reasoning_content in the thinking mode must be passed back to the API.","type":"invalid_request_error"}}`, body, nil},
	} {
		got := refusedInMessages(400, []byte(c.msg), c.body)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.msg, got, c.want)
		}
	}
}
