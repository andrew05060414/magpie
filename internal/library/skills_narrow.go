package library

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// A tick on the Library's skills page changes one skill's agents, yet the
// change wrote every agent's MCP files, hooks, instructions and every
// skill again, each skill's copies hashed, and the page then read every
// agent's skill folders through: with 300 skills and 13 agents a tick
// took 40 seconds to write and 6 more to read back (Andrew, on Windows).
// A change to some skills alone writes and reads those skills alone.

// changeSkills is change for one to the skills named alone (every one when
// names is nil): their agents, or their being in the library at all. Only
// those skills are written into the agents (syncSkillsOnly), and nothing
// else of theirs. Should f, or what change does after it, have changed
// anything else, or should the change reach what a sync of skills alone
// doesn't write (the skill router, a project's skills, a subagent's), every
// agent is written as change does.
func changeSkills(names []string, f func(l *Library) error) (*Result, error) {
	var scope map[string]bool
	if names != nil {
		scope = map[string]bool{}
		for _, n := range names {
			scope[n] = true
		}
	}
	return changePart(f, changeKind{skills: true, scope: scope})
}

// skips is whether a sync of some skills alone leaves the skill so named
// as it is.
func (l *Library) skips(name string) bool { return l.only != nil && !l.only[name] }

// inScope is whether name is one of scope's, nil being every skill.
func inScope(scope map[string]bool, name string) bool { return scope == nil || scope[name] }

// skillsAlone is whether the skills in scope can be written without the
// rest of the library: the router lists every skill an agent is given in
// one file, and a project's skills, and the skills it turns off, are
// written by the project's sync.
func (l *Library) skillsAlone(scope map[string]bool) bool {
	if l.SkillRouter {
		return false
	}
	// A skill whose source is gone, or was, is the whole sync's: its first
	// step marks it dangling (or drops it after the skills CLI's remove),
	// and a dangling skill is given to no agent.
	for _, s := range l.Skills {
		if inScope(scope, s.Name) && !s.Source.remote() && (s.Gone != "" || sourceGone(s.Name)) {
			return false
		}
	}
	for _, p := range l.Projects {
		for _, m := range []map[string][]string{p.Skills, p.SkillsOff} {
			for n := range m {
				if inScope(scope, n) {
					return false
				}
			}
		}
	}
	return true
}

// skillNames is the names of the library's skills in scope.
func (l *Library) skillNames(scope map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, s := range l.Skills {
		if inScope(scope, s.Name) {
			out[s.Name] = true
		}
	}
	return out
}

// subagentsLose is whether a skill of had is gone from the library and
// named by a subagent, whose file names only the skills the library has
// (renderSubagent): that file is the whole sync's to write.
func (l *Library) subagentsLose(had map[string]bool) bool {
	for _, s := range l.Subagents {
		for _, n := range s.Skills {
			if had[n] && l.skill(n) == nil {
				return true
			}
		}
	}
	return false
}

// beyondSkills is the library but for the skills in scope and what a sync
// writes of them, as saved: a change to those skills alone leaves it as it
// was. The skill groups are only the page's. Nil when it can't be told.
func (l *Library) beyondSkills(scope map[string]bool) []byte {
	// l itself, those taken out and put back: a copy would copy its lock
	applied, groups, skills := l.Applied, l.SkillGroups, l.Skills
	defer func() { l.Applied, l.SkillGroups, l.Skills = applied, groups, skills }()
	l.Applied, l.SkillGroups, l.Skills = nil, nil, nil
	for _, s := range skills {
		if !inScope(scope, s.Name) {
			l.Skills = append(l.Skills, s)
		}
	}
	b, err := json.Marshal(l)
	if err != nil {
		return nil
	}
	return b
}

// syncSkillsOnly is sync for a change to some skills alone (changeSkills):
// each agent's entries of those skills, a gone agent's too, and
// ~/.agents/skills'. Nothing of the other skills, the MCP servers, the
// instructions or the rest is looked at, which the change left as they
// were.
func (l *Library) syncSkillsOnly(scope map[string]bool) *Result {
	res := &Result{Changed: []string{}, Problems: []Problem{}, skillsOnly: true, skillsScope: scope}
	l.olds = nil
	l.only = scope
	defer func() { l.only = nil }()
	all := Targets()
	gone := l.held(all)
	l.twinsWhole(all) // agents reading one folder (twins.go)
	for _, step := range skillSteps(all, gone, res, nil) {
		step(l)
	}
	return res
}

// WentBack is whether a skill r took out of the library went back to the
// agents it was brought in from: their own skills, which the page lists
// as found, are new.
func (r *Result) WentBack() bool { return r != nil && r.wentBack }

// SkillsOnly is whether r wrote some of the agents' skills alone
// (changeSkills).
func (r *Result) SkillsOnly() bool { return r != nil && r.skillsOnly }

// SkillsScope is the skills r wrote, when it wrote some skills alone and
// not every one.
func (r *Result) SkillsScope() map[string]bool {
	if !r.SkillsOnly() {
		return nil
	}
	return r.skillsScope
}

// skillProblem is whether p is one a sync of r's skills alone finds again,
// or finds gone: a skill of its scope, and an agent's skills as a whole
// (its manifest or index), which that sync writes again.
func (r *Result) skillProblem(p Problem) bool {
	if p.What == "skills" {
		return true
	}
	name, ok := strings.CutPrefix(p.What, "skill:")
	return ok && inScope(r.skillsScope, name)
}

// SkillsPart is the page's part a change to some skills alone can change:
// their rows, the names of those gone from the library, and the agents'
// own skills by their names (SameNameSkills, whose Given the ticks move).
type SkillsPart struct {
	Skills   []SkillView     `json:"skills"`
	Gone     []string        `json:"gone"`
	SameName []SameNameSkill `json:"sameNameSkills"`
}

// ReadSkills is the part of the page of the skills in scope (every one
// when it is nil), as Read has it, for the answer to a change to those
// skills alone (changeSkills): nothing else of the page is read, which
// went through every agent's skill folders, seconds of each tick.
// problems are those standing.
func ReadSkills(problems []Problem, scope map[string]bool) (*SkillsPart, error) {
	mu.Lock()
	locked := true
	forget := func() {}
	defer func() {
		if locked {
			forget()
			mu.Unlock()
		}
	}()
	l, err := load()
	if err != nil {
		return nil, err
	}
	forget = readParts()
	targets, _ := targetsAsleep(false)
	of := problemsOf(problems)
	tr := &tracer{}
	v := &SkillsPart{Skills: []SkillView{}, Gone: []string{}}
	for _, s := range l.Skills {
		if inScope(scope, s.Name) {
			v.Skills = append(v.Skills, l.skillView(s, targets, tr, of))
		}
	}
	for n := range scope {
		if l.skill(n) == nil {
			v.Gone = append(v.Gone, n)
		}
	}
	slices.Sort(v.Gone)
	// the copies out of date are read without the lock, as Read does
	forget()
	mu.Unlock()
	locked = false
	l.only = scope
	behind := l.behind(targets)
	for i := range v.Skills {
		v.Skills[i].Behind = behind[v.Skills[i].Name]
	}
	if v.SameName = sameNameSkills(l); v.SameName == nil {
		v.SameName = []SameNameSkill{}
	}
	return v, nil
}

// problemsOf is, for a What, the problems with it by agent, or nil.
func problemsOf(problems []Problem) func(what string) map[string]string {
	return func(what string) map[string]string {
		m := map[string]string{}
		for _, p := range problems {
			if p.What == what {
				m[p.Agent] = p.Error
			}
		}
		if len(m) == 0 {
			return nil
		}
		return m
	}
}

// SkillAgentUpdate is one skill's agents, in a batch of them.
type SkillAgentUpdate struct {
	Name   string   `json:"name"`
	Agents []string `json:"agents"`
}

// SkillsAgentsBatch sets the agents of several skills in one write: the
// clicks made on the skills page while one was being written, sent
// together. A skill named twice takes its last agents. Every name is
// checked before any skill is changed.
func SkillsAgentsBatch(items []SkillAgentUpdate) (*Result, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("no skills to give the agents")
	}
	want := map[string][]string{}
	var names []string
	for _, it := range items {
		if _, ok := want[it.Name]; !ok {
			names = append(names, it.Name)
		}
		want[it.Name] = it.Agents
	}
	return changeSkills(names, func(l *Library) error {
		for _, n := range names {
			if l.skill(n) == nil {
				return fmt.Errorf("no skill called %s", n)
			}
		}
		for _, n := range names {
			l.skill(n).Agents = slices.Sorted(slices.Values(want[n]))
		}
		return nil
	})
}
