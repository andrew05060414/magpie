package redact

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// A tool's output is often one line of megabytes. knownSpans asks at each
// known value in it whether it is a package's name, and that read the line
// from its start each time: 1 to 8 MB held the masking for many minutes,
// with mu held. Four times the text takes about four
// times as long, not sixteen.
func TestKnownValuesInOneLongLine(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const name = "zq8hunterpass42"
	mu.Lock()
	values["{{SECRET_longline}}"] = name
	addKnown("{{SECRET_longline}}", name)
	mu.Unlock()
	unit := strings.Repeat("lorem ipsum dolor sit amet ", 37) + name + " "
	took := func(kb int) time.Duration {
		s := strings.Repeat(unit, kb<<10/len(unit))
		best := time.Hour
		for range 3 {
			from := time.Now()
			n := len(knownSpans(s, Options{Secrets: true}))
			best = min(best, time.Since(from))
			if want := strings.Count(s, name); n != want {
				t.Fatalf("%d KB: %d of %d places found", kb, n, want)
			}
		}
		return best
	}
	small, large := took(256), took(1024)
	t.Logf("256 KB %v, 1 MB %v", small, large)
	if large > 9*small {
		t.Fatalf("1 MB took %v, 256 KB %v: the line is read again for each value in it", large, small)
	}
}

// What names a package right before it is still read, however long the
// line, and nothing further back makes one.
func TestPackageNamedLateInALongLine(t *testing.T) {
	const name = "drizzle-orm"
	pad := strings.Repeat("lorem ipsum dolor ", 10_000)
	for _, c := range []struct {
		before, after string
		want          bool
	}{
		{"pnpm add ", "", true},
		{pad + "pnpm add ", "", true},
		{pad + "&& pnpm add -D postgres ", " zod", true},
		{pad + "; npm i ", "", true},
		{pad + "$(npm i ", ")", true},
		{pad + "\npip install ", "", true},
		{pad + "xnpm i ", "", false},
		{pad + "npm i postgres; echo ", "", false},
		{pad + "npm i postgres > ", "", false},
		{pad + "npm i --token ", "", false},
		{pad + "npm i\n", "", false},
		{pad, "", false},
		{"npm i " + pad, "", false}, // further than installWindow
		{pad + "\nimport { eq } from '", "'", true},
		{pad + "\n     1→import ", "", true},
		{pad + "require( '", "')", true},
		{pad + "the token from '", "'", false},
		{pad + "\n  ", ` = "0.36.4"`, true},
		{pad, ` = "0.36.4"`, false},
	} {
		a := len(c.before)
		if got := packageAt(c.before+name+c.after, a, a+len(name)); got != c.want {
			t.Errorf("after …%q, before %q: %v, want %v", c.before[max(0, a-30):], c.after, got, c.want)
		}
	}
	// a word the window cuts in two is not read as a line's start
	for n := installWindow - 12; n < installWindow+12; n++ {
		s := "xnpm i " + strings.Repeat("a", n) + " " + name
		if installedAt(s, len(s)-len(name), len(s)) {
			t.Fatalf("xnpm read as npm %d bytes back", n)
		}
	}
}

// outsideShapes looks for a made-up key only where it would touch a find,
// and lets go of the same finds as reading the whole text for it does.
func TestOutsideShapesReadsWhereAFindIs(t *testing.T) {
	made := map[string]string{}
	for i := range 26 {
		made[fmt.Sprintf("sk-%08d", i)] = "API_KEY"
		made[strings.Repeat(string(rune('a'+i)), 3)+"qwxyz"] = "USERNAME"
	}
	mu.Lock()
	prev := shapes
	shapes = made
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		shapes = prev
		mu.Unlock()
	})
	keys := make([]string, 0, len(made))
	for f := range made {
		keys = append(keys, f)
	}
	slices.Sort(keys)
	touches := func(s string, x span) bool {
		for f, kind := range made {
			in := s
			if foldStandIn(kind) {
				in = lowerASCII(s)
			}
			for a := 0; a+len(f) <= len(in); a++ {
				if in[a:a+len(f)] == f && x.start < a+len(f) && x.end > a {
					return true
				}
			}
		}
		return false
	}
	r := rand.New(rand.NewPCG(1, 2))
	gone, stayed := 0, 0
	for range 300 {
		var b strings.Builder
		for range 5 {
			b.WriteString(strings.Repeat("x", r.IntN(9)))
			f := keys[r.IntN(len(keys))]
			if r.IntN(3) == 0 {
				f = strings.ToUpper(f)
			}
			b.WriteString(f)
		}
		s := b.String()
		var found, want []span
		for range 8 {
			a := r.IntN(len(s))
			x := span{start: a, end: min(len(s), a+1+r.IntN(12))}
			found = append(found, x)
			if !touches(s, x) {
				want = append(want, x)
			}
		}
		gone, stayed = gone+len(found)-len(want), stayed+len(want)
		if got := outsideShapes(s, found); !slices.Equal(got, want) {
			t.Fatalf("%q: kept %v, want %v", s, got, want)
		}
	}
	if gone == 0 || stayed == 0 {
		t.Fatalf("%d finds let go, %d kept: nothing told apart", gone, stayed)
	}
}

// BenchmarkOutsideShapes is a 2 MB body with a find every 2 KB, in a
// session that has made 6000 keys.
func BenchmarkOutsideShapes(b *testing.B) {
	made := map[string]string{}
	for i := range 6000 {
		made[fmt.Sprintf("sk-%032d", i)] = "API_KEY"
	}
	mu.Lock()
	prev := shapes
	shapes = made
	mu.Unlock()
	b.Cleanup(func() {
		mu.Lock()
		shapes = prev
		mu.Unlock()
	})
	s := strings.Repeat("lorem ipsum dolor sit amet, ", 2<<20/28)
	var found []span
	for a := 0; a+20 < len(s); a += 2 << 10 {
		found = append(found, span{start: a, end: a + 20})
	}
	for b.Loop() {
		outsideShapes(s, slices.Clone(found))
	}
}
