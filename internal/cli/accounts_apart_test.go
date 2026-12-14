package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// `magpie accounts apart claude [on|off]` (#9811) takes no flag or other
// word as on or off: each is refused with its usage and nothing is
// written; with no Claude account it can't be turned on, and asked
// without on or off it says it is off.
func TestAccountsApartTakesOnlyOnOrOff(t *testing.T) {
	agyCLIHome(t, false)
	for _, args := range [][]string{{"--help"}, {"claude", "--help"}, {"claude", "yes"}, {"codex", "on"}, {"claude", "on", "now"}} {
		_, err := said(t, func() error { return accountsCmd(append([]string{"accounts", "apart"}, args...)) })
		if err == nil || !strings.Contains(err.Error(), "usage: magpie accounts apart claude [on|off]") {
			t.Fatalf("accounts apart %v: %v", args, err)
		}
	}
	if _, err := said(t, func() error { return accountsCmd([]string{"accounts", "apart", "claude", "on"}) }); err == nil {
		t.Fatal("turned on with no Claude account")
	}
	if _, err := os.Stat(provider.Path()); !os.IsNotExist(err) {
		t.Fatalf("providers.json written: %v", err)
	}
	out, err := said(t, func() error { return accountsCmd([]string{"accounts", "apart", "claude"}) })
	if err != nil || !strings.HasPrefix(out, "off ·") || provider.ClaudeIsolated() {
		t.Fatalf("accounts apart claude: %q, %v", out, err)
	}
}

// `magpie accounts apart agy-cli [on|off]` is off till turned on, can be
// turned on before switch-only, saying it changes nothing until then, and
// says how agy has to be started; it takes no other word as on or off.
func TestAccountsApartAgy(t *testing.T) {
	agyCLIHome(t, true)
	run := func(args ...string) (string, error) {
		return said(t, func() error { return accountsCmd(append([]string{"accounts"}, args...)) })
	}
	want := func(has string, args ...string) {
		t.Helper()
		if out, err := run(args...); err != nil || !strings.Contains(out, has) {
			t.Fatalf("accounts %v: %q, %v; want %q", args, out, err, has)
		}
	}
	for _, args := range [][]string{{"apart", "agy-cli", "yes"}, {"apart", "agy-cli", "--help"}, {"apart", "agy-cli", "on", "now"}} {
		if _, err := run(args...); err == nil || !strings.Contains(err.Error(), "magpie accounts apart agy-cli [on|off]") {
			t.Fatalf("accounts %v: %v", args, err)
		}
	}
	want("off ·", "apart", "agy-cli")
	want(provider.AgyFileStorageEnv+"=1", "apart", "agy-cli", "on")
	want("switch-only agy-cli on", "apart", "agy-cli")
	if !provider.AgyApartSet() || provider.AgyApart() {
		t.Fatalf("set %v, on %v before switch-only", provider.AgyApartSet(), provider.AgyApart())
	}
	want("not the Antigravity app", "switch-only", "agy-cli", "on")
	if !provider.AgyApart() {
		t.Fatal("not on with switch-only on")
	}
	want("on · magpie switches agy in a file of its own", "apart", "agy-cli")
	want("once agy has quit", "switch-only", "agy-cli", "on")
	want("share one sign-in again", "apart", "agy-cli", "off")
	if provider.AgyApartSet() {
		t.Fatal("still set")
	}
	want("once both have quit", "switch-only", "agy-cli", "on")
}
