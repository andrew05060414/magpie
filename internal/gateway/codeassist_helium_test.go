package gateway

import "testing"

func TestGeminiHeliumThinkingLevel(t *testing.T) {
	if got := geminiGeneration("gemini-helium"); got != 4 {
		t.Fatalf("geminiGeneration(gemini-helium) = %d, want 4", got)
	}
	for _, tc := range []struct {
		name   string
		effort string
		want   string
	}{
		{"minimal", "minimal", "minimal"},
		{"low", "low", "low"},
		{"medium", "medium", "medium"},
		{"high", "high", "high"},
		{"xhigh", "xhigh", "xhigh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := parseChat([]byte(`{"model":"gcp-ai/gemini-helium","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"`+tc.effort+`"}`))
			if err != nil {
				t.Fatalf("parseChat: %v", err)
			}
			got := thinkingConfig(req, "gemini-helium", false, "")
			if got == nil {
				t.Fatalf("thinkingConfig returned nil")
			}
			if _, hasBudget := got["thinkingBudget"]; hasBudget {
				t.Fatalf("unexpected thinkingBudget in %v", got)
			}
			if got["thinkingLevel"] != tc.want {
				t.Fatalf("thinkingLevel = %v, want %q", got["thinkingLevel"], tc.want)
			}
		})
	}
}
