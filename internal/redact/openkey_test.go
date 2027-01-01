package redact

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// keyLines are n lines of a private key's body, 64 characters each, the same
// every run and no one's key.
func keyLines(n int) []string {
	const base64 = alnum + "+/"
	seed := uint32(20261207)
	lines := make([]string, n)
	for i := range lines {
		b := make([]byte, 64)
		for j := range b {
			seed = seed*1664525 + 1013904223
			b[j] = base64[(seed>>16)%uint32(len(base64))]
		}
		lines[i] = string(b)
	}
	return lines
}

// keyEdge is a key block's BEGIN or END line: keyEdge("BEGIN", "RSA PRIVATE KEY").
func keyEdge(edge, label string) string { return "-----" + edge + " " + label + "-----" }

// A private key cut off before its END line is a key still. A tool's output
// over its limit ends part way through one, and a session read back from its
// file ends where the write stopped. The rule waited for the END line, so
// what had come of the key went to the vendor as written.
func TestPrivateKeyCutShortIsMasked(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	o := Options{Secrets: true}
	lines := keyLines(4)
	open := keyEdge("BEGIN", "OPENSSH PRIVATE KEY") + "\n" + strings.Join(lines, "\n")
	gone := func(t *testing.T, out string) {
		t.Helper()
		for _, l := range lines[:3] {
			if strings.Contains(unmarked(out), l) {
				t.Fatalf("a line of the key went as written: %s", out)
			}
		}
	}

	t.Run("after a whole line", func(t *testing.T) {
		out, n := Mask("$ cat id_ed25519\n"+open+"\n[output truncated]", o)
		gone(t, out)
		if want := regexp.MustCompile(`^\$ cat id_ed25519\n-----BEGIN OPENSSH PRIVATE KEY-----\n\{\{PRIVATE_KEY_[a-z2-7]{8}\}\}\n\[output truncated\]$`); n != 1 || !want.MatchString(out) {
			t.Fatalf("%d masked: %q", n, out)
		}
	})
	t.Run("part way through a line", func(t *testing.T) {
		out, _ := Mask(keyEdge("BEGIN", "RSA PRIVATE KEY")+"\n"+strings.Join(lines[:3], "\n")+"\n"+lines[3][:30], o)
		gone(t, out)
	})
	t.Run("with the headers an old PEM has", func(t *testing.T) {
		out, _ := Mask(keyEdge("BEGIN", "RSA PRIVATE KEY")+"\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,0123456789ABCDEF\n\n"+strings.Join(lines, "\n"), o)
		gone(t, out)
	})
	t.Run("in a message", func(t *testing.T) {
		content, _ := json.Marshal(open + "\n[output truncated]")
		out, n := MaskJSON([]byte(`{"messages":[{"role":"user","content":`+string(content)+`}]}`), o)
		gone(t, string(out))
		if n != 1 || !json.Valid(out) {
			t.Fatalf("%d masked: %s", n, out)
		}
	})
	t.Run("in a tool call's arguments", func(t *testing.T) {
		inner, _ := json.Marshal(map[string]string{"command": "cat > id_ed25519 <<'EOF'\n" + open})
		out, _ := MaskJSON(chatWithCall(string(inner)), o)
		gone(t, argsOf(t, out)[0])
	})
	// upstream's cutKeySpans looked at the last BEGIN line only, and the
	// first key went as written. Forget: a case before this one has made
	// that key known, and a known one is masked wherever it is
	t.Run("two, one after the other", func(t *testing.T) {
		Forget()
		more := strings.Join(keyLines(8)[4:], "\n")
		out, n := Mask(open+"\n\n"+keyEdge("BEGIN", "RSA PRIVATE KEY")+"\n"+more+"\n[output truncated]", o)
		gone(t, out)
		if n != 2 || strings.Contains(unmarked(out), more) {
			t.Fatalf("%d masked: %q", n, out)
		}
	})
	t.Run("in what is archived", func(t *testing.T) {
		gone(t, Scrub(open+"\n[output truncated]"))
		content, _ := json.Marshal(open + "\n[output truncated]")
		gone(t, string(ScrubJSON([]byte(`{"messages":[{"role":"user","content":`+string(content)+`}]}`))))
	})
}

// A whole key is one value still, its END line with it, and what only names
// a key's first line is no key: a sentence, an example of one short line, a
// public key and a certificate go as written. A line is short under 16
// characters of base64: upstream's keyLinesAfter takes a longer one for a
// key's, one a page ends with … too.
func TestPrivateKeyCutShortLeavesTheRest(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	o := Options{Secrets: true}
	lines := strings.Join(keyLines(3), "\n")

	whole := keyEdge("BEGIN", "OPENSSH PRIVATE KEY") + "\n" + lines + "\n" + keyEdge("END", "OPENSSH PRIVATE KEY")
	if out, n := Mask(whole, o); n != 1 || !regexp.MustCompile(`^\{\{PRIVATE_KEY_[a-z2-7]{8}\}\}$`).MatchString(out) {
		t.Fatalf("a whole key: %d masked: %q", n, out)
	}
	for _, in := range []string{
		"the line " + keyEdge("BEGIN", "RSA PRIVATE KEY") + " is how a key's file starts",
		keyEdge("BEGIN", "OPENSSH PRIVATE KEY") + "\nthen the key's own lines, and its END line after them",
		keyEdge("BEGIN", "RSA PRIVATE KEY") + "\nMIIEowIBAAKC...\n",
		keyEdge("BEGIN", "PUBLIC KEY") + "\n" + lines + "\n" + keyEdge("END", "PUBLIC KEY"),
		keyEdge("BEGIN", "CERTIFICATE") + "\n" + lines,
	} {
		if out, n := Mask(in, o); n != 0 || out != in {
			t.Errorf("%q went as %q", in, out)
		}
	}
}
