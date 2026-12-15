package library

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// othersLooked is the paths of looks at the skills named others, but for
// the entries of ~/.agents/skills: a sync reads that folder's entries
// through once an agent (readSharedOwn), for the user's own skill going
// by a library skill's name in its SKILL.md, which no folder name tells.
func othersLooked(looks map[string]int, others ...string) []string {
	shared := filepath.Clean(sharedSkillsDir()) + string(filepath.Separator)
	var out []string
	for p := range looks {
		rest, ok := strings.CutPrefix(filepath.Clean(p), shared)
		if ok && !strings.ContainsRune(rest, filepath.Separator) {
			continue
		}
		for _, o := range others {
			if strings.Contains(p, o) {
				out = append(out, p)
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

// Toggling one skill's agents in a large library must not walk or touch
// untouched skills, instructions, or MCP configs, and ReadSkills must
// return only the scoped skill(s).
func TestSkillChangeLooksAtOnlyChangedSkills(t *testing.T) {
	h := sandbox(t)
	names := make([]string, 20)
	for i := range names {
		names[i] = fmt.Sprintf("nsk-%02d", i)
	}
	skillsGiven(t, h, names...)
	// Put claude in copy mode to ensure copy-mode agents also skip untouched skills.
	ok(t)(SetSkillHow("claude", HowCopy))

	looks := countLooks(t)
	res := ok(t)(SkillAgents("nsk-00", []string{"claude"}))
	if !res.SkillsOnly() {
		t.Fatal("SkillAgents ran a full sync instead of syncSkillsOnly")
	}
	scope := res.SkillsScope()
	if len(scope) != 1 || !scope["nsk-00"] {
		t.Fatalf("unexpected scope: %v", scope)
	}
	if touched := othersLooked(looks(), names[1:]...); len(touched) > 0 {
		t.Fatalf("narrow skill sync touched %d untouched skill paths, %s first", len(touched), touched[0])
	}

	// Verify nsk-00 was updated on disk (removed from codex, kept on claude)
	// and untouched skills remain intact on disk and in Applied.Skills.
	if exists(filepath.Join(h, ".codex/skills/nsk-00")) {
		t.Fatal("codex still has nsk-00 after unticking")
	}
	if !exists(filepath.Join(h, ".claude/skills/nsk-00/SKILL.md")) {
		t.Fatal("claude lost nsk-00")
	}
	for _, other := range []string{"nsk-01", "nsk-19"} {
		if !exists(filepath.Join(h, ".codex/skills", other, "SKILL.md")) {
			t.Fatalf("codex lost untouched %s", other)
		}
		if !exists(filepath.Join(h, ".claude/skills", other, "SKILL.md")) {
			t.Fatalf("claude lost untouched %s", other)
		}
	}

	// ReadSkills with scope returns only nsk-00 without touching other skills.
	looks = countLooks(t)
	part, err := ReadSkills(res.Standing(nil), scope)
	if err != nil {
		t.Fatal(err)
	}
	views := part.Skills
	if len(views) != 1 || views[0].Name != "nsk-00" {
		t.Fatalf("ReadSkills returned %d skills, want [nsk-00]", len(views))
	}
	if !slices.Equal(views[0].Agents, []string{"claude"}) {
		t.Fatalf("ReadSkills nsk-00 agents = %v, want [claude]", views[0].Agents)
	}
	if touched := othersLooked(looks(), names[1:]...); len(touched) > 0 {
		t.Fatalf("ReadSkills looked at untouched skill path %s", touched[0])
	}
}

// SkillsAgentsBatch coalesces multiple skill updates into one lock, save,
// and narrow sync, deduplicating repeated skill names (last wins) and
// validating all names atomically before mutating.
func TestSkillsAgentsBatchDeduplicatesAndNarrowSyncs(t *testing.T) {
	h := sandbox(t)
	skillsGiven(t, h, "bat-a", "bat-b", "bat-c", "bat-keep")

	// Unknown skill name fails atomically without mutating bat-a.
	if _, err := SkillsAgentsBatch([]SkillAgentUpdate{
		{Name: "bat-a", Agents: []string{"claude"}},
		{Name: "no-such-skill", Agents: []string{"codex"}},
	}); err == nil {
		t.Fatal("expected error for unknown skill in batch")
	}
	if !exists(filepath.Join(h, ".codex/skills/bat-a/SKILL.md")) {
		t.Fatal("failed batch mutated bat-a on disk")
	}

	looks := countLooks(t)
	res := ok(t)(SkillsAgentsBatch([]SkillAgentUpdate{
		{Name: "bat-a", Agents: []string{"claude"}},
		{Name: "bat-b", Agents: []string{"codex"}},
		{Name: "bat-a", Agents: []string{"codex"}}, // last wins for bat-a
	}))
	if !res.SkillsOnly() {
		t.Fatal("SkillsAgentsBatch ran full sync")
	}
	scope := res.SkillsScope()
	if len(scope) != 2 || !scope["bat-a"] || !scope["bat-b"] {
		t.Fatalf("unexpected batch scope: %v", scope)
	}
	if touched := othersLooked(looks(), "bat-c", "bat-keep"); len(touched) > 0 {
		t.Fatalf("batch narrow sync touched untouched skill path %s", touched[0])
	}
	if exists(filepath.Join(h, ".claude/skills/bat-a")) {
		t.Fatal("bat-a still in claude after last-wins override to [codex]")
	}
	if !exists(filepath.Join(h, ".codex/skills/bat-a/SKILL.md")) {
		t.Fatal("bat-a missing from codex")
	}
	if exists(filepath.Join(h, ".claude/skills/bat-b")) || !exists(filepath.Join(h, ".codex/skills/bat-b/SKILL.md")) {
		t.Fatal("bat-b not updated to [codex]")
	}
	if !exists(filepath.Join(h, ".claude/skills/bat-keep/SKILL.md")) || !exists(filepath.Join(h, ".codex/skills/bat-keep/SKILL.md")) {
		t.Fatal("bat-keep was disturbed")
	}
}

// Shared ~/.agents/skills and copy mode stay accurate under narrow sync.
func TestSkillChangeSharedAndCopyMode(t *testing.T) {
	h := sandbox(t)
	skillsGiven(t, h, "shr-a", "shr-b")
	ok(t)(SetSkillHow("claude", HowCopy))
	ok(t)(SetSkillsWhere(SkillsInShared))

	// Both skills should be in ~/.agents/skills.
	if !exists(filepath.Join(h, ".agents/skills/shr-a/SKILL.md")) || !exists(filepath.Join(h, ".agents/skills/shr-b/SKILL.md")) {
		t.Fatal("expected shr-a and shr-b in ~/.agents/skills")
	}

	// Untick shr-a from claude (copy mode) while keeping shr-b untouched.
	res := ok(t)(SkillAgents("shr-a", []string{"codex"}))
	if !res.SkillsOnly() {
		t.Fatal("expected narrow sync with SharedSkills enabled")
	}
	if exists(filepath.Join(h, ".claude/skills/shr-a")) {
		t.Fatal("claude copy of shr-a not removed")
	}
	if !exists(filepath.Join(h, ".claude/skills/shr-b/SKILL.md")) {
		t.Fatal("claude copy of untouched shr-b was removed")
	}
	// SharedSkills keeps shr-a in ~/.agents/skills.
	if !exists(filepath.Join(h, ".agents/skills/shr-a/SKILL.md")) {
		t.Fatal("~/.agents/skills lost shr-a")
	}
}

// Narrow skill sync falls back to full sync when the skill router is active,
// when a project has a skill override for the changed skill, or when a
// change touches fields beyond Skill.Agents.
func TestSkillChangeFallsBackWhenNeeded(t *testing.T) {
	h := sandbox(t)
	skillsGiven(t, h, "fb-a", "fb-b")

	// 1. Beyond-skills mutation inside changeSkills falls back to full sync.
	res, err := changeSkills([]string{"fb-a"}, func(l *Library) error {
		l.skill("fb-a").Agents = []string{"claude"}
		l.CopySkills = !l.CopySkills
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.SkillsOnly() {
		t.Fatal("expected fallback to full sync when CopySkills changed")
	}

	// 2. Skill router active falls back to full sync.
	ok(t)(SetSkillRouter(true))
	if res := ok(t)(SkillAgents("fb-a", []string{"codex"})); res.SkillsOnly() {
		t.Fatal("expected fallback to full sync when SkillRouter is enabled")
	}
	ok(t)(SetSkillRouter(false))
	if res := ok(t)(SkillAgents("fb-a", []string{"claude", "codex"})); !res.SkillsOnly() {
		t.Fatal("expected narrow sync once SkillRouter is disabled")
	}

	// 3. Project with SkillsOff for fb-a falls back when fb-a changes,
	//    but stays narrow when fb-b (not in SkillsOff) changes.
	proj := filepath.Join(h, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkillsOff(proj, []string{"fb-a"}, []string{"claude"}))
	if res := ok(t)(SkillAgents("fb-b", []string{"claude"})); !res.SkillsOnly() {
		t.Fatal("expected narrow sync for fb-b unaffected by project SkillsOff")
	}
	if res := ok(t)(SkillAgents("fb-a", []string{"codex"})); res.SkillsOnly() {
		t.Fatal("expected fallback to full sync for fb-a with project SkillsOff")
	}
}

// Narrow skill sync keeps problems from untouched skills, MCP, and
// instructions while replacing problems for skills in its scope.
func TestSkillChangeKeepsOtherProblems(t *testing.T) {
	was := []Problem{
		{Agent: "claude", What: "skill:a", Error: "old-a"},
		{Agent: "claude", What: "skill:b", Error: "keep-b"},
		{Agent: "codex", What: "mcp:fs", Error: "keep-mcp"},
		{Agent: "codex", What: "instructions", Error: "keep-instr"},
	}
	now := []Problem{{Agent: "codex", What: "skill:a", Error: "new-a"}}
	got := (&Result{Problems: now, skillsOnly: true, skillsScope: map[string]bool{"a": true}}).Standing(was)
	want := []Problem{was[1], was[2], was[3], now[0]}
	if !slices.Equal(got, want) {
		t.Fatalf("standing after scoped skill sync: %v, want %v", got, want)
	}
	gotAll := (&Result{Problems: now, skillsOnly: true}).Standing(was)
	wantAll := []Problem{was[2], was[3], now[0]}
	if !slices.Equal(gotAll, wantAll) {
		t.Fatalf("standing after all-skills sync: %v, want %v", gotAll, wantAll)
	}
}

// Scale test: with 100 skills present, toggling 1 skill via SkillAgents
// touches zero paths belonging to the 99 untouched skills.
func TestSkillAgentsNarrowSyncScale(t *testing.T) {
	h := sandbox(t)
	names := make([]string, 100)
	for i := range names {
		names[i] = fmt.Sprintf("scale-%03d", i)
	}
	skillsGiven(t, h, names...)
	looks := countLooks(t)
	res := ok(t)(SkillAgents("scale-000", []string{"claude"}))
	if !res.SkillsOnly() {
		t.Fatal("expected narrow sync at 100-skill scale")
	}
	if touched := othersLooked(looks(), names[1:]...); len(touched) > 0 {
		t.Fatalf("scale narrow sync touched untouched skill path %s", touched[0])
	}
}

// What a sync of some skills alone writes is what a whole sync would:
// a whole sync after ticks, a copy mode, ~/.agents/skills kept and a
// removal finds nothing left to write.
func TestSkillChangeLeavesNothingForAWholeSync(t *testing.T) {
	h := sandbox(t)
	skillsGiven(t, h, "eq-a", "eq-b", "eq-c", "eq-d")
	ok(t)(SetSkillHow("codex", HowCopy))
	ok(t)(SetSkillsWhere(SkillsInShared))
	if res := ok(t)(Sync()); len(res.Changed) > 0 {
		t.Fatalf("a whole sync with nothing changed wrote %v", res.Changed)
	}
	steps := []func() (*Result, error){
		func() (*Result, error) { return SkillAgents("eq-a", []string{"claude"}) },
		func() (*Result, error) { return SkillAgents("eq-a", []string{"codex", "pi"}) },
		func() (*Result, error) {
			return SkillsAgentsBatch([]SkillAgentUpdate{{Name: "eq-b", Agents: nil}, {Name: "eq-c", Agents: []string{"codex"}}})
		},
		func() (*Result, error) {
			return SomeSkillsAgents([]string{"eq-b", "eq-d"}, []string{"claude", "gemini"}, true)
		},
		func() (*Result, error) { return RemoveSkills([]string{"eq-d"}) },
	}
	for i, step := range steps {
		res := ok(t)(step())
		if !res.SkillsOnly() {
			t.Fatalf("step %d wrote the whole library", i)
		}
		if again := ok(t)(Sync()); len(again.Changed) > 0 || len(again.Problems) > 0 {
			t.Fatalf("after step %d a whole sync still wrote %v (problems %v)", i, again.Changed, again.Problems)
		}
	}
	for _, d := range []string{".claude/skills", ".codex/skills", ".agents/skills"} {
		if exists(filepath.Join(h, d, "eq-d")) {
			t.Fatalf("eq-d, removed, is still in %s", d)
		}
	}
	if !exists(filepath.Join(h, ".codex/skills/eq-c/SKILL.md")) || exists(filepath.Join(h, ".claude/skills/eq-c")) {
		t.Fatal("eq-c isn't Codex's alone")
	}
}
