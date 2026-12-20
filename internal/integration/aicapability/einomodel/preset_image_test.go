package einomodel

import (
	"context"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"net/http"
	"testing"
	"time"
)

func TestPresetImageRefusesCrossOriginAndOwnedText(t *testing.T) {
	p := ai.PresetImage{Provider: "zhipu", Model: "glm-image", Ability: "generation", Variant: "bigmodel-image-v1", Rates: ai.OfficialModelRates{OutputImagePerItem: 100000}, Bound: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, OutputImageItems: 1}}
	if _, ok := NewPresetImageProbe(p, "https://example.org"); ok {
		t.Fatal("origin")
	}
	w, ok := NewPresetImageProbe(p, "https://open.bigmodel.cn/api/paas/v4")
	if !ok || w.Digest() == "" {
		t.Fatal("wire")
	}
	out := SendPlatformTest(context.Background(), w, "test", "fake", time.Now().Add(-time.Hour), func(context.Context) bool { return true }, NewOwnedImageTransport(nil))
	if out.Sent {
		t.Fatal("expired")
	}
	r, _ := http.NewRequest(http.MethodPost, "https://grsaiapi.com/v1/chat/completions", nil)
	if _, err := NewOwnedImageTransport(map[string]string{"grsaiapi.com": "198.18.10.1"}).RoundTrip(r); err != errRegisteredAddressBlocked {
		t.Fatal(err)
	}
}
