package library

// afterTick is what the page reads back after a tick, the way the GUI
// does: only the skills a narrow sync touched, or the whole library after
// a whole sync.
func afterTick(res *Result) (any, error) {
	if res.SkillsOnly() && !res.WentBack() {
		return ReadSkills(res.Standing(nil), res.SkillsScope())
	}
	return Read(res.Problems)
}
