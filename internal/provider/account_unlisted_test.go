package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// When every enabled account of a multi-account provider explicitly lists
// its models and omits the requested model (e.g. only Pro accounts are on
// while an Ultra account is off or capped), AccountsFor keeps them in left
// instead of promoting them into out. A routing group or fallback chain
// with another capable provider then routes to the capable provider rather
// than hitting accounts whose plans lack the model.
func TestAccountsForKeepsExplicitlyLackingAccountsInLeft(t *testing.T) {
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	spec := "@magpie-community/agy-cli-auth"
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]map[string]any{
		"agy-cli":   {"type": "oauth", "access": "a1", "refresh": "r1", "expires": 4102444800000, "accountId": "pro1@example.com"},
		"agy-cli#2": {"type": "oauth", "access": "a2", "refresh": "r2", "expires": 4102444800000, "accountId": "pro2@example.com"},
		"agy-cli#3": {"type": "oauth", "access": "a3", "refresh": "r3", "expires": 4102444800000, "accountId": "ultra@example.com"},
	})
	proModels := []string{"gemini-4-hydrogen", "gemini-3.1-flash-image"}
	ultraModels := []string{"gemini-4-hydrogen", "gemini-4-neon", "gemini-3.1-flash-image"}
	plugin.UseCached([]plugin.Provider{{
		ID:      "agy-cli",
		Spec:    spec,
		Name:    "Antigravity CLI",
		Methods: []plugin.Method{{Type: "oauth", Label: "Sign in"}},
		Accounts: []plugin.Account{
			{Key: "agy-cli", Type: "oauth", Models: proModels},
			{Key: "agy-cli#2", Type: "oauth", Models: proModels},
			{Key: "agy-cli#3", Type: "oauth", Models: ultraModels},
		},
		Models: listedModels(t, `[
			{"id":"gemini-4-hydrogen","name":"Gemini 4 Hydrogen"},
			{"id":"gemini-4-neon","name":"Gemini 4 Neon"},
			{"id":"gemini-3.1-flash-image","name":"Gemini 3.1 Flash Image"}
		]`),
	}})
	t.Cleanup(func() { plugin.UseCached(nil) })

	// Only the two Pro accounts are enabled; the Ultra account is off.
	saveLogins(t,
		savedLogin{Agent: "plugin:agy-cli", User: "pro1@example.com", Home: "agy-cli", On: true},
		savedLogin{Agent: "plugin:agy-cli", User: "pro2@example.com", Home: "agy-cli#2", On: true},
		savedLogin{Agent: "plugin:agy-cli", User: "ultra@example.com", Home: "agy-cli#3", On: false},
	)
	ps := pluginAccounts()
	i := slices.IndexFunc(ps, func(p Provider) bool { return p.ID == "agy-cli" })
	if i < 0 {
		t.Fatalf("no agy-cli provider in %v", ps)
	}
	p := ps[i]

	// Both Pro accounts explicitly list models without gemini-4-neon:
	// neither should be promoted into out.
	out, left, barred := p.AccountsFor("gemini-4-neon", nil)
	if len(out) != 0 || !slices.Equal(usersOf(left), []string{"pro1@example.com", "pro2@example.com"}) || len(barred) != 0 {
		t.Fatalf("only Pro on: out=%v left=%v barred=%v, want empty out and both Pro in left", usersOf(out), usersOf(left), usersOf(barred))
	}
	// A model they do list stays in out.
	out, left, barred = p.AccountsFor("gemini-4-hydrogen", nil)
	if !slices.Equal(usersOf(out), []string{"pro1@example.com", "pro2@example.com"}) || len(left) != 0 || len(barred) != 0 {
		t.Fatalf("hydrogen: out=%v left=%v barred=%v, want both Pro in out", usersOf(out), usersOf(left), usersOf(barred))
	}
	// Direct model test fallback still picks left[0] when nothing is barred.
	if got, ok := p.accountFor("gemini-4-neon"); !ok || got.Account == nil || got.Account.User != "pro1@example.com" {
		t.Fatalf("accountFor(neon) = %+v, %v; want pro1@example.com fallback", got.Account, ok)
	}

	// Turn Ultra on, then hold Ultra at its usage cap: Pro accounts must
	// still stay in left rather than being promoted into out.
	saveLogins(t,
		savedLogin{Agent: "plugin:agy-cli", User: "pro1@example.com", Home: "agy-cli", On: true},
		savedLogin{Agent: "plugin:agy-cli", User: "pro2@example.com", Home: "agy-cli#2", On: true},
		savedLogin{Agent: "plugin:agy-cli", User: "ultra@example.com", Home: "agy-cli#3", On: true},
	)
	ps = pluginAccounts()
	i = slices.IndexFunc(ps, func(p Provider) bool { return p.ID == "agy-cli" })
	p = ps[i]
	out, left, barred = p.AccountsFor("gemini-4-neon", func(a AccountOn) bool {
		return a.Account.User == "ultra@example.com"
	})
	if len(out) != 0 || !slices.Equal(usersOf(left), []string{"pro1@example.com", "pro2@example.com"}) || !slices.Equal(usersOf(barred), []string{"ultra@example.com"}) {
		t.Fatalf("Ultra held: out=%v left=%v barred=%v, want empty out, Pro in left, Ultra in barred", usersOf(out), usersOf(left), usersOf(barred))
	}
}

// Even when the listing Codex account is held at a cap, a sibling account
// whose cached list is older than the model (listLags) is still recognized
// as lagging and kept in out, while an account with a fresh list lacking
// the model stays in left.
func TestAccountsForLaggingAccountWhenListingAccountIsHeld(t *testing.T) {
	p := twoPlusAccounts(t)
	now := time.Now()
	hourAgo, dayAgo := now.Add(-time.Hour), now.Add(-24*time.Hour)
	keepList(t, "work@example.com", now, "9.0.0",
		map[string]time.Time{"gpt-5.5": dayAgo, "gpt-6.1-sol": hourAgo}, "gpt-5.5", "gpt-6.1-sol")

	// Stale list fetched before gpt-6.1-sol was listed: me@ stays in out.
	keepList(t, "me@example.com", dayAgo, "9.0.0", nil, "gpt-5.5")
	out, left, barred := p.AccountsFor("gpt-6.1-sol", func(a AccountOn) bool {
		return a.Account.User == "work@example.com"
	})
	if !slices.Equal(usersOf(out), []string{"me@example.com"}) || len(left) != 0 || !slices.Equal(usersOf(barred), []string{"work@example.com"}) {
		t.Fatalf("stale sibling: out=%v left=%v barred=%v, want me@ in out", usersOf(out), usersOf(left), usersOf(barred))
	}

	// Fresh list fetched after gpt-6.1-sol was listed: me@ stays in left.
	keepList(t, "me@example.com", now, "9.0.0", nil, "gpt-5.5")
	out, left, barred = p.AccountsFor("gpt-6.1-sol", func(a AccountOn) bool {
		return a.Account.User == "work@example.com"
	})
	if len(out) != 0 || !slices.Equal(usersOf(left), []string{"me@example.com"}) || !slices.Equal(usersOf(barred), []string{"work@example.com"}) {
		t.Fatalf("fresh lacking sibling: out=%v left=%v barred=%v, want me@ in left", usersOf(out), usersOf(left), usersOf(barred))
	}
}

func TestModelUnservedMatchesUnavailableToAccount(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want bool
	}{
		{"agy account refusal", `Antigravity (local agy CLI): agy bridge: model gemini-4-neon is unavailable to this agy account; another signed-in agy account lists it`, true},
		{"plan refusal", `{"error":{"message":"model gemini-4-neon is unavailable for your plan"}}`, true},
		{"temporarily unavailable", `{"error":{"message":"model gemini-4-neon is temporarily unavailable"}}`, false},
		{"maintenance unavailable", `{"error":{"message":"model gemini-4-neon is temporarily unavailable for maintenance"}}`, false},
		{"currently unavailable", `{"error":{"message":"model gemini-4-neon is currently unavailable, please retry"}}`, false},
		{"region unavailable", `{"error":{"message":"model gemini-4-neon is unavailable in your region"}}`, false},
		{"region unavailable for", `{"error":{"message":"model gemini-4-neon is unavailable for your region"}}`, false},
		{"unauthenticated unavailable", `{"error":{"message":"model gemini-4-neon is unavailable to unauthenticated users"}}`, false},
	} {
		if got := ModelUnserved.MatchString(tc.body); got != tc.want {
			t.Errorf("%s: ModelUnserved.MatchString = %v, want %v", tc.name, got, tc.want)
		}
	}
}
