package library

import (
	"path/filepath"
	"strings"
	"testing"
)

// A hook that runs a program with args goes to Claude Code as its exec
// form (command + args, no shell between); an agent that runs a command
// line through its shell isn't given it, and says why. A Windows command
// line goes to Codex as its own commandWindows.
func TestHooksExecFormAndWindowsCommand(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	codexHooks := filepath.Join(h, ".codex/hooks.json")

	ok(t)(SaveHook("", Hook{Name: "guard", Event: "claude:PreToolUse", Matcher: "Bash|Read", Command: "D:/bin/hookc.exe",
		Args: []string{"pre_tool_dispatch.py", "--host", "claude"}, Timeout: 5, Agents: []string{"claude"}}))
	if got := hooksOf(t, settings, "PreToolUse"); len(got) != 1 ||
		got[0] != `{"hooks":[{"args":["pre_tool_dispatch.py","--host","claude"],"command":"D:/bin/hookc.exe","timeout":5,"type":"command"}],"matcher":"Bash|Read"}` {
		t.Errorf("claude PreToolUse: %v", got)
	}

	res, err := SaveHook("", Hook{Name: "stop", Event: "turn-end", Command: "python.exe", Args: []string{"lang.py"},
		Agents: []string{"claude", "codex"}})
	if err != nil || len(res.Problems) != 1 || res.Problems[0].Agent != "codex" || !strings.Contains(res.Problems[0].Error, "args") {
		t.Fatalf("saved with args for codex: %v %+v", err, res)
	}
	if got := hooksOf(t, settings, "Stop"); len(got) != 1 || got[0] != `{"hooks":[{"args":["lang.py"],"command":"python.exe","type":"command"}]}` {
		t.Errorf("claude Stop: %v", got)
	}
	if got := hooksOf(t, codexHooks, "Stop"); len(got) != 0 {
		t.Errorf("codex was given a hook with args, which it would run without them: %v", got)
	}
	ok(t)(HookAgents("stop", []string{"claude"}))

	ok(t)(SaveHook("", Hook{Name: "post", Event: "codex:PostToolUse", Matcher: "*", Command: `python3 "post.py" --host codex`,
		CommandWindows: "D:/bin/hookc.exe post.py --host codex", Agents: []string{"codex"}}))
	if got := hooksOf(t, codexHooks, "PostToolUse"); len(got) != 1 ||
		got[0] != `{"hooks":[{"command":"python3 \"post.py\" --host codex","commandWindows":"D:/bin/hookc.exe post.py --host codex","type":"command"}],"matcher":"*"}` {
		t.Errorf("codex PostToolUse: %v", got)
	}
	if _, err := SaveHook("", Hook{Name: "both", Event: "turn-end", Command: "x", Args: []string{"y"}, CommandWindows: "z"}); err == nil {
		t.Error("a hook with args and a Windows command line was kept")
	}
}

// A hook the user wrote in exec form, or with Codex's commandWindows, is
// brought in as it is: the file isn't changed, and the library's hook
// runs the same program.
func TestFoundExecHooksBroughtIn(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	mine := `{"hooks":{"PostToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"D:/bin/hookc.exe","args":["post.py","--host","claude"],"timeout":5}]}]}}`
	write(t, settings, mine)
	codexHooks := filepath.Join(h, ".codex/hooks.json")
	codexMine := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"python3 lang.py","commandWindows":"py lang.py","statusMessage":"Checking language","additionalContextLimit":120}]}]}}`
	write(t, codexHooks, codexMine)

	fs := foundHooks(t)
	cl, cx := foundBy(fs, "claude", "D:/bin/hookc.exe post.py --host claude"), foundBy(fs, "codex", "python3 lang.py")
	if cl == nil || cl.Hook == nil || cx == nil || cx.Hook == nil {
		t.Fatalf("found: %+v", fs)
	}
	ok(t)(ImportHooks([]string{cl.Key, cx.Key}))
	if got := read(t, settings); got != mine {
		t.Errorf("bringing it in changed claude's file:\n%s", got)
	}
	if got := read(t, codexHooks); got != codexMine {
		t.Errorf("bringing it in changed codex's file:\n%s", got)
	}
	v, _ := Read(nil)
	if len(v.Hooks) != 2 {
		t.Fatalf("library hooks: %+v", v.Hooks)
	}
	for _, hv := range v.Hooks {
		switch hv.Command {
		case "D:/bin/hookc.exe":
			if strings.Join(hv.Args, " ") != "post.py --host claude" || hv.Event != "claude:PostToolUse" {
				t.Errorf("claude's: %+v", hv.Hook)
			}
		case "python3 lang.py":
			if hv.CommandWindows != "py lang.py" || hv.StatusMessage != "Checking language" || hv.ContextLimit != 120 {
				t.Errorf("codex's: %+v", hv.Hook)
			}
		default:
			t.Errorf("hook: %+v", hv.Hook)
		}
	}
	if len(v.FoundHooks) != 0 {
		t.Errorf("still found: %+v", v.FoundHooks)
	}
}

// A hook renamed or described anew writes the same entry: the agent's file
// is left as it is, so Codex's trust in it (by its place) stays.
func TestHookRenameLeavesTheFile(t *testing.T) {
	h := sandbox(t)
	codexHooks := filepath.Join(h, ".codex/hooks.json")
	mine := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"python3 a.py"}]},{"hooks":[{"type":"command","command":"python3 b.py"}]}]}}`
	write(t, codexHooks, mine)
	fs := foundHooks(t)
	a := foundBy(fs, "codex", "python3 a.py")
	if a == nil || a.Hook == nil {
		t.Fatalf("found: %+v", fs)
	}
	ok(t)(ImportHooks([]string{a.Key}))
	v, _ := Read(nil)
	if len(v.Hooks) != 1 {
		t.Fatalf("library hooks: %+v", v.Hooks)
	}
	re := *v.Hooks[0].Hook
	old := re.Name
	re.Name, re.Description = "renamed", "says what it does"
	ok(t)(SaveHook(old, re))
	if got := read(t, codexHooks); got != mine {
		t.Errorf("renaming the hook rewrote codex's file:\n%s", got)
	}
	v, _ = Read(nil)
	if len(v.Hooks) != 1 || v.Hooks[0].Name != "renamed" || len(v.FoundHooks) != 1 { // b.py, never brought in
		t.Errorf("after the rename: hooks %+v, found %+v", v.Hooks, v.FoundHooks)
	}
}

// Codex's hooks in its config.toml and in the system's requirements.toml
// are listed, from those files, and neither brought in nor removed.
func TestCodexTOMLHooksListedOnly(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".codex/hooks.json"), `{"hooks":{}}`)
	cfg := filepath.Join(h, ".codex/config.toml")
	cfgText := "model = \"x\"\n\n[[hooks.Interrupt]]\n\n[[hooks.Interrupt.hooks]]\ntype = \"command\"\ncommand = \"bun cli.js hook interrupt\"\ntimeout = 3\n\n[hooks.state.\"a:interrupt:0:0\"]\ntrusted_hash = \"sha256:1\"\n"
	write(t, cfg, cfgText)
	req := filepath.Join(h, "requirements.toml")
	reqText := "[hooks]\nwindows_managed_dir = 'D:\\x'\n\n[[hooks.PreToolUse]]\nmatcher = \"*\"\n\n[[hooks.PreToolUse.hooks]]\ntype = \"command\"\ncommand = \"python3 guard.py\"\nstatusMessage = \"Checking\"\n"
	write(t, req, reqText)
	was := codexRequirements
	codexRequirements = func() string { return req }
	t.Cleanup(func() { codexRequirements = was })

	fs := foundHooks(t)
	in, sys := foundBy(fs, "codex", "bun cli.js hook interrupt"), foundBy(fs, "codex", "python3 guard.py")
	if in == nil || in.Why != "config" || in.File != cfg || in.Event != "Interrupt" || in.Timeout != 3 || in.Hook != nil {
		t.Fatalf("config.toml's hook: %+v", in)
	}
	if sys == nil || sys.Why != "managed" || sys.File != req || sys.Matcher != "*" || sys.Hook != nil {
		t.Fatalf("requirements' hook: %+v", sys)
	}
	if _, err := ImportHooks([]string{in.Key}); err == nil {
		t.Error("a config.toml hook was brought in")
	}
	if _, err := RemoveFoundHooks([]string{sys.Key}); err == nil {
		t.Error("a system hook was removed")
	}
	if read(t, cfg) != cfgText || read(t, req) != reqText {
		t.Error("a TOML file changed")
	}
}

// One hook synced between a Mac and Windows: a command line on the Mac, a
// program with args on Windows, where the user's own same entry isn't
// written a second time.
func TestHookWindowsArgs(t *testing.T) {
	guard := Hook{Name: "guard", Event: "claude:PreToolUse", Matcher: "Bash", Command: `python3 "/a/pre.py" --host claude`,
		CommandWindows: "D:/bin/hookc.exe", ArgsWindows: []string{"pre.py", "--host", "claude"}, Timeout: 5, Agents: []string{"claude"}}
	mac := `{"hooks":[{"command":"python3 \"/a/pre.py\" --host claude","timeout":5,"type":"command"}],"matcher":"Bash"}`
	win := `{"hooks":[{"args":["pre.py","--host","claude"],"command":"D:/bin/hookc.exe","timeout":5,"type":"command"}],"matcher":"Bash"}`
	for os, want := range map[string]string{"darwin": mac, "windows": win} {
		t.Run(os, func(t *testing.T) {
			settings := filepath.Join(sandbox(t), ".claude/settings.json")
			onOS(t, os)
			write(t, settings, `{"hooks":{"PreToolUse":[`+want+`]}}`)
			ok(t)(SaveHook("", guard))
			if got := hooksOf(t, settings, "PreToolUse"); len(got) != 1 || got[0] != want {
				t.Errorf("claude PreToolUse: %v", got)
			}
		})
	}
	if _, err := SaveHook("", Hook{Name: "alone", Event: "turn-end", Command: "x", ArgsWindows: []string{"y"}}); err == nil {
		t.Error("Windows args with no Windows program were kept")
	}
}
