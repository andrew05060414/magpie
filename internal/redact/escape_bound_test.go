package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

// A key at a line's start, in JSON text read as it is written, has the n of
// the \n before it: a .jsonl log a tool printed, a JSON file inside a
// tool's result. The n is in every key's bound, so the key was part of a
// longer word and went to the vendor as written. The letter of an escape
// for a line break or a tab is no part of a word.
func TestKeyAfterAnEscapedLineBreakIsMasked(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	o := Options{Secrets: true}
	for _, in := range []string{
		`{"log":"token created:\n` + ghToken + `\ndone"}`,
		`{"log":"key\t` + openaiKey + `"}`,
		`{"log":"first\r\n` + ghToken + `"}`,
	} {
		out, n := Mask(in, o)
		if n != 1 || strings.Contains(unmarked(out), ghToken) || strings.Contains(unmarked(out), openaiKey) {
			t.Errorf("%q: %d masked, went as %q", in, n, out)
		}
		if back := Restore(out, false); back != in {
			t.Errorf("round trip: %q → %q → %q", in, out, back)
		}
	}

	// a tool's result that is itself JSON, as the gateway sends it and as
	// it is archived
	inner, _ := json.Marshal(map[string]string{"log": "line 1\n" + ghToken})
	content, _ := json.Marshal(string(inner))
	body := []byte(`{"messages":[{"role":"user","content":` + string(content) + `}]}`)
	if out, n := MaskJSON(body, o); n != 1 || strings.Contains(unmarked(string(out)), ghToken) {
		t.Errorf("in a message: %d masked: %s", n, out)
	}
	if out := ScrubJSON(body); strings.Contains(string(out), ghToken) {
		t.Errorf("archived as written: %s", out)
	}
}

// A letter that is no escape is a letter still: a key inside a longer word
// is no key. Upstream's quoted.go (22a2777e9) intentionally reads escaped
// line breaks and tabs at any backslash depth (including `\\n` in nested
// JSON), so `C:\\n` + ghToken is masked there by design.
func TestKeyInsideAWordAfterNIsNoKey(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	for _, in := range []string{
		"token" + ghToken,
	} {
		if out, n := Mask(in, Options{Secrets: true}); n != 0 || out != in {
			t.Errorf("%q went as %q", in, out)
		}
	}
}
