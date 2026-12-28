package aicapability

import (
	"crypto/sha256"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"testing"
	"time"
)

func TestBoundedCommerceOriginAndLimit(t *testing.T) {
	const ch = "deepseek-official-chat-v1"
	d, ok := providerpreset.PlatformTextProfile(ch)
	if !ok {
		t.Fatal(ch)
	}
	ep := fmt.Sprintf("%x", sha256.Sum256([]byte(d.BaseURL())))
	now := time.Now()
	c := NewBoundedCommerceCapacity(d.BillingService, ch, "future-model", ep, ep, d.Currency, ep, 32000, now)
	if !c.Valid() || !c.Bounded() || !c.CurrentAt(now) || c.CurrentAt(now.Add(25*time.Hour)) {
		t.Fatal(c)
	}
	for _, mutate := range []func(*CommerceModelCapacity){
		func(v *CommerceModelCapacity) { v.Provider = "openai" },
		func(v *CommerceModelCapacity) { v.Snapshot = "unbound" },
		func(v *CommerceModelCapacity) { v.InferenceDigest = fmt.Sprintf("%x", sha256.Sum256(nil)) },
		func(v *CommerceModelCapacity) { v.Version = CommerceModelCapacityVersion },
	} {
		b := c
		mutate(&b)
		if b.Valid() {
			t.Fatal(b)
		}
	}
	if TestAbilityLimit("bailian", "qwen", CommerceActionTestAbilityV2) != 70000 || TestAbilityLimit("bailian", "qwen", CommerceActionTestAbility) != 0 || TestAbilityLimit("unknown", "x", CommerceActionTestAbilityV2) != 0 {
		t.Fatal("unexpected action limit")
	}
	in, out, ok := CommerceUSDRates(1000000, 2100000, 7000000)
	if !ok || in != 142858 || out != 300000 {
		t.Fatal(in, out, ok)
	}
}
