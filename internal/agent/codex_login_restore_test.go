package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
)

// Use real Sync/config/session paths under codexHome's synthetic, offline fixture.
func TestCodexSwitchLoginRestoresOnlyObservedTransition(t *testing.T) {
	const signedIn = `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`
	for _, scenario := range []string{"relogin", "locked thread", "custom provider", "manual pick", "API mode", "legacy unmarked", "quota still held", "unknown login", "disconnect"} {
		t.Run(scenario, func(t *testing.T) {
			home, read := codexHome(t, signedIn, "")
			dir := filepath.Join(home, ".codex")
			auth := filepath.Join(dir, "auth.json")
			cx := codex(home)
			codexTakesOver(t, cx)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			sync := func() { t.Helper(); check(cx.Sync()) }
			provider := func(want string) {
				t.Helper()
				got, _ := edit.GetTOMLTop(filepath.Join(dir, "config.toml"), "model_provider")
				if got != want {
					t.Fatalf("provider = %q, want %q", got, want)
				}
			}
			if scenario != "legacy unmarked" {
				check(cx.Fields[0].Set("fake/m1"))
				provider("")
			}
			check(os.Remove(auth))
			if scenario == "legacy unmarked" {
				check(cx.Fields[0].Set("fake/m1"))
			}
			sync()
			provider("magpie")
			// Recreate the agent: the recovery must survive a process restart.
			cx = codex(home)
			switch scenario {
			case "custom provider":
				check(edit.SetTOMLTop(filepath.Join(dir, "config.toml"), edit.KV{Path: "model_provider", Value: "my-relay"}))
			case "manual pick":
				check(cx.Fields[0].Set("fake/m1"))
			case "API mode":
				check(cx.Field("login").Set("api"))
			case "disconnect":
				check(cx.Unwire())
			case "unknown login":
				check(os.WriteFile(auth, []byte("{"), 0600))
				sync()
				provider("magpie")
			case "quota still held":
				codexUsedUp = func() bool { return true }
			}
			var release func()
			const threadID = "019a0000-0000-7000-8000-0000000000d3"
			if scenario == "locked thread" {
				watchCodexThreads(t)
				path := codexThreadOn(t, dir, threadID, "magpie")
				old := time.Now().Add(-10 * time.Minute)
				check(os.Chtimes(path, old, old))
				release = holdCodexThreadLock(t, dir, threadID)
			}
			check(os.WriteFile(auth, []byte(signedIn), 0600))
			sync()
			switch scenario {
			case "custom provider":
				provider("my-relay")
				return
			case "manual pick", "API mode", "legacy unmarked":
				provider("magpie")
				return
			case "disconnect":
				provider("")
				if strings.Contains(read(), "fake/m1") {
					t.Fatal("reconnected after disconnect")
				}
				return
			case "locked thread":
				provider("magpie")
				if p := codexRowOn(t, dir, threadID); p != "magpie" {
					t.Fatalf("locked thread moved to %q", p)
				}
				release()
				sync()
				if p := codexRowOn(t, dir, threadID); p != "openai" {
					t.Fatalf("released thread: provider = %q", p)
				}
			case "quota still held":
				provider("magpie")
				codexUsedUp = func() bool { return false }
				sync()
			}
			provider("")
			if !cx.Beside() || !strings.Contains(read(), `model = "fake/m1"`) {
				t.Fatal("did not restore prior beside config")
			}
			before := read()
			sync()
			if read() != before {
				t.Fatal("a second sync changed the recovered config")
			}
		})
	}
}
