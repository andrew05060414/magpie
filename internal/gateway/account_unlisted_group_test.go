package gateway

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func setupAgyPluginAccounts(t *testing.T, ultraOn bool) {
	t.Helper()
	fresh(t)
	plugin.UseCached(nil)
	t.Cleanup(func() { plugin.UseCached(nil) })
	defer plugin.ListInBackground(plugin.ListInBackground(false))

	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		p := filepath.Join(settings.Dir(), name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	spec := "@magpie-community/agy-cli-auth"
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]map[string]any{
		"agy-cli":   {"type": "oauth", "access": "a1", "refresh": "r1", "expires": 4102444800000, "accountId": "pro1@example.com"},
		"agy-cli#2": {"type": "oauth", "access": "a2", "refresh": "r2", "expires": 4102444800000, "accountId": "pro2@example.com"},
		"agy-cli#3": {"type": "oauth", "access": "a3", "refresh": "r3", "expires": 4102444800000, "accountId": "ultra@example.com"},
	})
	write("logins.json", []map[string]any{
		{"agent": "plugin:agy-cli", "user": "pro1@example.com", "home": "agy-cli", "on": true},
		{"agent": "plugin:agy-cli", "user": "pro2@example.com", "home": "agy-cli#2", "on": true},
		{"agent": "plugin:agy-cli", "user": "ultra@example.com", "home": "agy-cli#3", "on": ultraOn},
	})
	plugin.Cached()
	models := []plugin.Model{
		{ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen", APIID: "gemini-4-hydrogen", NPM: "@ai-sdk/openai-compatible", URL: "https://agy.invalid/v1", Context: 1000, Output: 100},
		{ID: "gemini-4-neon", Name: "Gemini 4 Neon", APIID: "gemini-4-neon", NPM: "@ai-sdk/openai-compatible", URL: "https://agy.invalid/v1", Context: 1000, Output: 100},
	}
	plugin.UseCached([]plugin.Provider{{
		ID:      "agy-cli",
		Spec:    spec,
		Name:    "Antigravity (local agy CLI)",
		NPM:     "@ai-sdk/openai-compatible",
		API:     "https://agy.invalid/v1",
		Methods: []plugin.Method{{Type: "oauth", Label: "Sign in"}},
		Accounts: []plugin.Account{
			{Key: "agy-cli", Type: "oauth", Models: []string{"gemini-4-hydrogen"}},
			{Key: "agy-cli#2", Type: "oauth", Models: []string{"gemini-4-hydrogen"}},
			{Key: "agy-cli#3", Type: "oauth", Models: []string{"gemini-4-hydrogen", "gemini-4-neon"}},
		},
		Models: models,
	}})
}

// When a routing group contains a multi-account plugin provider whose only
// enabled accounts explicitly omit the model (e.g. Pro accounts without
// gemini-4-neon while Ultra is off) alongside a capable provider (gcp),
// planGroup keeps the lacking accounts in pl.left/pl.unlisted instead of
// promoting them into pl.order ahead of the capable provider.
func TestGroupSkipsProviderWhoseEnabledAccountsLackModel(t *testing.T) {
	setupAgyPluginAccounts(t, false)
	gcp := &scripted{replies: []reply{{429, "", `{"error":{"message":"Resource exhausted"}}`}, {200, "", chatOK}}}
	scriptedOn(t, "gcp", provider.Chat, gcp)
	if err := provider.Save(provider.Provider{
		ID: "gcp", Name: "GCP AI", Chat: mustFindProvider(t, "gcp").Chat,
		Models:  []string{"gemini-4-neon"},
		Key:     "k-gcp-1",
		KeyName: "GCP-1",
		Keys:    []provider.KeyAccount{{Name: "GCP-2", Key: "k-gcp-2"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		ID:      "auto-neon",
		Name:    "Auto Neon",
		Members: []string{"agy-cli/gemini-4-neon", "gcp/gemini-4-neon"},
	}); err != nil {
		t.Fatal(err)
	}

	g, ms, ok := provider.FindGroup("group/auto-neon")
	if !ok {
		t.Fatal("group/auto-neon not found")
	}
	s := New()
	cands, pl := s.planGroup(g.Live(), ms, provider.Chat)

	// Only GCP keys should be in the planned order; agy-cli Pro accounts stay
	// in pl.left (Unlisted) and pl.unlisted.
	for _, c := range cands {
		if c.p.ID == "agy-cli" {
			t.Fatalf("lacking agy-cli account promoted into group order: %+v", cands)
		}
	}
	if len(cands) != 2 {
		t.Fatalf("expected 2 gcp candidates, got %d: %+v", len(cands), cands)
	}
	var unlistedWho []string
	for _, w := range pl.left {
		if plainUnlisted(w) && w.Provider == "agy-cli" {
			unlistedWho = append(unlistedWho, w.Who)
		}
	}
	if !slices.Equal(unlistedWho, []string{"pro1@example.com", "pro2@example.com"}) {
		t.Fatalf("expected both Pro accounts in pl.left as plain unlisted, got %v (left=%+v)", unlistedWho, pl.left)
	}

	// End-to-end: GCP key 1 hits 429, request fails over directly to GCP key 2
	// without ever touching agy-cli.
	code, body := postAs(t, s, "", `{"model":"group/auto-neon","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || gcp.n != 2 {
		t.Fatalf("got %d %s (gcp calls=%d), want 200 from second gcp key", code, body, gcp.n)
	}
}

// When nothing else in the plan lists the model and no capable account is
// held/capped/barred (e.g. a brand-new or custom model not yet in cached
// lists), both direct calls and single-provider groups still fall back to
// trying pl.unlisted instead of failing locally.
func TestUnlistedFallbackWhenNothingElseInPlanListsModel(t *testing.T) {
	setupAgyPluginAccounts(t, false)
	p := mustFindProvider(t, "agy-cli")
	s := New()

	// Direct call to a model none of the enabled accounts list.
	cs, pl := s.plan(p, "gemini-4-brand-new", provider.Chat)
	if len(cs) != 2 || len(pl.order) != 2 || len(pl.unlisted) != 0 {
		t.Fatalf("direct fallback: cands=%d order=%d unlisted=%d, want 2 promoted", len(cs), len(pl.order), len(pl.unlisted))
	}
	for _, w := range pl.order {
		if w.Unlisted {
			t.Errorf("promoted order row still marked Unlisted: %+v", w)
		}
	}

	// Group whose only member omits the model: still promotes pl.unlisted.
	if err := provider.SaveGroup(provider.Group{
		ID:      "only-agy",
		Name:    "Only Agy",
		Members: []string{"agy-cli/gemini-4-brand-new"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}
	g, ms, ok := provider.FindGroup("group/only-agy")
	if !ok {
		t.Fatal("group/only-agy not found")
	}
	cs, pl = s.planGroup(g.Live(), ms, provider.Chat)
	if len(cs) != 2 || len(pl.order) != 2 || len(pl.unlisted) != 0 {
		t.Fatalf("group fallback: cands=%d order=%d unlisted=%d, want 2 promoted", len(cs), len(pl.order), len(pl.unlisted))
	}
}

// When the only capable account (Ultra) is held at its usage cap and sibling
// accounts (Pro) explicitly omit the model, the gateway must return 429
// (usage cap reached) rather than promoting the lacking Pro accounts or
// falling through to 404.
func TestCappedCapableAccountDoesNotPromoteUnlistedSibling(t *testing.T) {
	setupAgyPluginAccounts(t, true)
	capUsage(t, map[string]float64{
		"ultra@example.com": 90,
		"pro1@example.com":  10,
		"pro2@example.com":  10,
	})
	if err := provider.SetAccountCap("agy-cli", "ultra@example.com", 80); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		ID:      "agy-neon",
		Name:    "Agy Neon",
		Members: []string{"agy-cli/gemini-4-neon"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/agy-neon","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusTooManyRequests || !strings.Contains(body, "usage cap reached") {
		t.Fatalf("got %d %s, want 429 usage cap reached (without promoting unlisted Pro accounts)", code, body)
	}
}

// Bug B defense-in-depth: agy-cli's 400 "model ... is unavailable to this agy
// account" is recognized as ModelUnserved, so a routing group fails over to
// the next member and rests only that model on that account.
func TestGroupFailsOverOnAgyUnavailableToAccount400(t *testing.T) {
	fresh(t)
	const agyUnavailable400 = `{"error":{"message":"Antigravity (local agy CLI): agy bridge: model gemini-4-neon is unavailable to this agy account; another signed-in agy account lists it"}}`
	agy := &scripted{replies: []reply{{400, "", agyUnavailable400}}}
	gcp := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "agy", provider.Chat, agy)
	scriptedOn(t, "gcp", provider.Chat, gcp)
	if err := provider.SaveGroup(provider.Group{
		ID:      "g",
		Name:    "G",
		Members: []string{"agy/m", "gcp/m"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}

	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || agy.n != 1 || gcp.n != 1 {
		t.Fatalf("got %d %s (agy=%d gcp=%d), want 200 failover to gcp", code, body, agy.n, gcp.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 2 || r.Tries[0].Status != 400 || r.Tries[0].Rest == nil || r.Tries[0].Rest.Key != "agy/m" {
		t.Fatalf("expected only agy/m to rest, got tries=%+v", r.Tries)
	}
	if _, wholeRested := restOf("agy"); wholeRested {
		t.Error("whole agy provider rested instead of gemini-4-neon alone")
	}
	if !modelRefused(400, []byte(agyUnavailable400)) {
		t.Error("modelRefused returned false for agy unavailable-to-account 400")
	}
	if !retryable(400, []byte(agyUnavailable400)) {
		t.Error("retryable returned false for agy unavailable-to-account 400")
	}
}

// When a group holds out a capable account (e.g. Ultra excluded by
// Group.Accounts) while a sibling account (Pro) explicitly omits the model,
// the gateway must return 403 rather than promoting the lacking Pro account.
func TestGroupAccountsHeldDoesNotPromoteUnlistedSibling(t *testing.T) {
	setupAgyPluginAccounts(t, true)
	if err := provider.SaveGroup(provider.Group{
		ID:       "held-agy",
		Name:     "Held Agy",
		Members:  []string{"agy-cli/gemini-4-neon"},
		Routing:  provider.Ordered,
		Accounts: []string{"agy-cli/pro1@example.com"},
	}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/held-agy","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusForbidden || !strings.Contains(body, "group") {
		t.Fatalf("got %d %s, want 403 group accounts held (without promoting unlisted Pro account)", code, body)
	}
}

// PlanGroup (the Routing group preview) keeps lacking agy-cli Pro accounts
// in Out (Unlisted) and puts only capable providers in Rows.
func TestPlanGroupLeavesLackingAgyAccountsInOut(t *testing.T) {
	setupAgyPluginAccounts(t, false)
	scriptedOn(t, "gcp", provider.Chat, &scripted{replies: []reply{{200, "", chatOK}}})
	if err := provider.Save(provider.Provider{
		ID: "gcp", Name: "GCP AI", Chat: mustFindProvider(t, "gcp").Chat,
		Models:  []string{"gemini-4-neon"},
		Key:     "k-gcp-1",
		KeyName: "GCP-1",
	}); err != nil {
		t.Fatal(err)
	}
	plan := PlanGroup(provider.Group{
		ID:      "preview-neon",
		Name:    "Preview Neon",
		Members: []string{"agy-cli/gemini-4-neon", "gcp/gemini-4-neon"},
	})
	if len(plan.Rows) != 1 || plan.Rows[0].Provider != "gcp" {
		t.Fatalf("plan.Rows = %+v, want single gcp row", plan.Rows)
	}
	var outWho []string
	for _, r := range plan.Out {
		if r.Provider == "agy-cli" && r.Unlisted {
			outWho = append(outWho, r.Who)
		}
	}
	if !slices.Equal(outWho, []string{"pro1@example.com", "pro2@example.com"}) {
		t.Fatalf("plan.Out agy-cli unlisted = %v, want both Pro accounts (out=%+v)", outWho, plan.Out)
	}
}

func mustFindProvider(t *testing.T, id string) provider.Provider {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatalf("provider.Find(%q): %v", id, err)
	}
	return *p
}
