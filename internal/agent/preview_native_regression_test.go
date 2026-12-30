package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDisconnectPreviewKeepsDryRunForFileAgents(t *testing.T) {
	home, _ := codexHome(t, "", "model = \"gpt-5.4\"\n")
	a := codex(home)
	if err := a.Apply("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	changes, err := DisconnectPreview(a, exe)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, change := range changes {
		for _, line := range change.Lines {
			if strings.Contains(line.Text, "gpt-5.4") || strings.Contains(line.Was, "gpt-5.4") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("Codex preview lost the restored model: %+v", changes)
	}
}

// A preview disconnects the copy of Codex, but must not notify the library:
// its registry may still refer to files outside the copy. A real disconnect
// does notify it, after making the same change to Codex's configuration.
func TestDisconnectPreviewSkipsRewired(t *testing.T) {
	for _, preview := range []bool{true, false} {
		name := "disconnect"
		if preview {
			name = "preview"
		}
		t.Run(name, func(t *testing.T) {
			home, read := codexHome(t, "", "model = \"gpt-5.4\"\n")
			a := codex(home)
			if err := a.Apply("model", "fake/m1"); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(read(), "fake/m1") {
				t.Fatal("fixture was not connected")
			}
			oldHook, oldDry := Rewired, disconnectDryRun.Load()
			t.Cleanup(func() { Rewired = oldHook; disconnectDryRun.Store(oldDry) })
			t.Setenv(dryProvidersVar, "")
			var calls []string
			Rewired = func(id string) { calls = append(calls, id) }
			var err error
			if preview {
				err = DryRun(a.ID)
			} else {
				err = a.Disconnect()
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := read(); !strings.Contains(got, "gpt-5.4") || strings.Contains(got, "fake/m1") {
				t.Errorf("disconnect did not restore the model: %q", got)
			}
			if preview && len(calls) != 0 {
				t.Errorf("preview notified Rewired: %v", calls)
			}
			if !preview && (len(calls) != 1 || calls[0] != a.ID) {
				t.Errorf("disconnect notified Rewired: %v, want [%s]", calls, a.ID)
			}
		})
	}
}
