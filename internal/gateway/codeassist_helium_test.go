package gateway

import "testing"

// A Chat client's reasoning_effort "minimal" goes to gemini-helium as the
// thinking level minimal; other efforts go the budget way (and are turned
// into a level by geminiBudgetAsLevel).
func TestGeminiHeliumMinimalThinkingLevel(t *testing.T) {
	req, err := parseChat([]byte(`{"model":"gcp-ai/gemini-helium","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"minimal"}`))
	if err != nil {
		t.Fatalf("parseChat: %v", err)
	}
	got := thinkingConfig(req, "gemini-helium", false, "")
	if _, hasBudget := got["thinkingBudget"]; hasBudget || got["thinkingLevel"] != "minimal" {
		t.Fatalf("thinkingConfig = %v, want thinkingLevel minimal and no budget", got)
	}
}
