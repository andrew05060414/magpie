package library

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"
)

// TestSkillTickTime times one tick on the Library's skills page: a skill's
// agents changed, and what the page reads back after it. It runs only with
// MAGPIE_TICK_TIME set to the number of skills (say 300), for a record of
// how long a tick takes, before and after a change to the path.
func TestSkillTickTime(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("MAGPIE_TICK_TIME"))
	if n <= 0 {
		t.Skip("set MAGPIE_TICK_TIME to a number of skills to time a tick")
	}
	h := sandbox(t)
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("tick-%04d", i)
	}
	start := time.Now()
	skillsGiven(t, h, names...)
	t.Logf("%d skills given to %d agents in %v", n, len(Targets()), time.Since(start))
	for i, agents := range [][]string{{"claude"}, {"claude", "codex"}, {"claude"}} {
		start = time.Now()
		res := ok(t)(SkillAgents(names[n/2], agents))
		synced := time.Since(start)
		start = time.Now()
		if _, err := afterTick(res); err != nil {
			t.Fatal(err)
		}
		t.Logf("tick %d: sync %v, read back %v", i, synced, time.Since(start))
	}
}
