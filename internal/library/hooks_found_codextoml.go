package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// codexRequirements is the file Codex reads its system requirements from,
// hooks a policy trusts among them (codex-rs config: requirements.toml in
// %ProgramData%\OpenAI\Codex on Windows, /etc/codex elsewhere). A variable
// so a test can point it into its sandbox.
var codexRequirements = func() string {
	if runtime.GOOS == "windows" {
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "OpenAI", "Codex", "requirements.toml")
	}
	return "/etc/codex/requirements.toml"
}

// codexTOMLFoundHooks are the hooks Codex runs from TOML rather than its
// hooks.json: [[hooks.<Event>]] tables in its config.toml, which other
// tools write and rewrite (codex-chatgpt-web's Interrupt hook), and in the
// system requirements, which no user's file holds. Both are listed only,
// Why saying which ("config" or "managed"), so every hook Codex runs is seen in one place;
// magpie writes neither file's hooks, so none is brought in or removed.
func codexTOMLFoundHooks(targets []*Target) []FoundHook {
	if !slices.ContainsFunc(targets, func(t *Target) bool { return !t.Gone && t.Agent.ID == "codex" && t.Agent.WSL == "" }) {
		return nil
	}
	var out []FoundHook
	for _, f := range []struct{ layer, path string }{
		{"config", filepath.Join(codexDir(), "config.toml")},
		{"managed", codexRequirements()},
	} {
		out = append(out, codexTOMLHooksIn(f.layer, f.path)...)
	}
	return out
}

func codexTOMLHooksIn(layer, path string) []FoundHook {
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "hooks") {
		return nil
	}
	var whole struct {
		Hooks map[string]any `toml:"hooks"`
	}
	if edit.UnmarshalTOML(edit.TOMLWithout(raw, "projects"), &whole) != nil {
		return nil
	}
	evs := make([]string, 0, len(whole.Hooks))
	for k := range whole.Hooks {
		evs = append(evs, k)
	}
	slices.Sort(evs)
	var out []FoundHook
	for _, ev := range evs {
		b, err := json.Marshal(whole.Hooks[ev])
		if err != nil {
			continue
		}
		var groups []json.RawMessage
		if json.Unmarshal(b, &groups) != nil {
			continue // "state", "windows_managed_dir": not a list of hooks
		}
		seen := map[string]int{}
		for _, e := range groups {
			var g struct {
				Matcher string           `json:"matcher"`
				Hooks   []map[string]any `json:"hooks"`
			}
			if json.Unmarshal(e, &g) != nil {
				continue
			}
			c := canonical(e)
			n := seen[c]
			seen[c]++
			f := FoundHook{Agent: "codex", Event: ev, Matcher: g.Matcher, File: path, Commands: []string{},
				Why: layer, entry: e, canon: c}
			for _, h := range g.Hooks {
				cmd, _ := h["command"].(string)
				if typ, _ := h["type"].(string); (typ == "" || typ == "command") && cmd != "" {
					f.Commands = append(f.Commands, cmd)
				} else {
					f.Commands = append(f.Commands, "("+typ+")")
				}
			}
			if len(g.Hooks) == 1 {
				f.Timeout = numberOf(g.Hooks[0]["timeout"])
			}
			f.Own = foundOwner(f.Commands)
			f.Key = foundKey(path, ev, c, n)
			out = append(out, f)
		}
	}
	return out
}
