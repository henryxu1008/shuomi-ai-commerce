package aicapability

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"testing"
)

func TestPresetTextBudget(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range append(providerpreset.Templates(), providerpreset.PlatformGRSaiTextSetup) {
		p, ok := providerpreset.PlatformTextProfile(id)
		account := TextTestAccount(p.BillingService)
		if !ok || p.BaseURL() == "" || account == "" || seen[account] {
			t.Fatal(id)
		}
		seen[account] = true
		limit := TextTestLimit(p.BillingService, "new.model-v1")
		if !(p.Currency == "USD" && limit == 10000 || p.Currency == "CNY" && limit == 70000) {
			t.Fatal(id, p.Currency, limit)
		}
	}
	if TextTestLimit("openai", "gpt-5.4-mini") != 240 || TextTestLimit("unknown", "any") != 0 || TextTestAccount("unknown") != "" {
		t.Fatal("cap")
	}
}
