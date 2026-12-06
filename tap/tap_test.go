package tap

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestPassCopiesEveryLineAndSeesIt(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	var seen []string
	pass(strings.NewReader("{\"a\":1}\n{\"b\":2}\nlast"), &out, func(line []byte) { seen = append(seen, string(line)) })
	if out.String() != "{\"a\":1}\n{\"b\":2}\nlast" {
		t.Errorf("passed on %q", out.String())
	}
	if strings.Join(seen, "|") != `{"a":1}|{"b":2}|last` {
		t.Errorf("saw %q", seen)
	}
}

func TestTrimmedLeavesOutALargeMeta(t *testing.T) {
	t.Parallel()
	small := []byte(`{"jsonrpc":"2.0","id":1,"result":{"_meta":{"x":1},"structuredContent":{"shown":true}}}`)
	if got := string(trimmed(small)); got != string(small) {
		t.Errorf("a small message changed: %s", got)
	}
	large, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "result": map[string]any{
		"_meta": map[string]any{"filler": strings.Repeat("x", MaxKept)}, "structuredContent": map[string]any{"shown": true},
	}})
	var message struct {
		Result struct {
			Meta       map[string]any `json:"_meta"`
			Structured map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(trimmed(large), &message); err != nil {
		t.Fatal(err)
	}
	if message.Result.Meta["_left_out_bytes"] == nil || message.Result.Structured["shown"] != true {
		t.Errorf("a large message was kept as %+v", message.Result)
	}
	if got := string(trimmed([]byte("not json"))); !strings.Contains(got, "unparsed") {
		t.Errorf("a line that is not JSON was kept as %s", got)
	}
}
