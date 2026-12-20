package providerpreset

import (
	"math"
	"regexp"
)

// These families share the synchronous endpoint but use distinct size controls.
// This selects a wire format only. Eligibility still requires the exact ID in
// GRSai's image price table, account registration and a successful test.
const (
	GRSaiImageGPT  = "grsai-gpt-v1"
	GRSaiImageNano = "grsai-nano-v1"
)

var (
	grsaiGPTFamily  = regexp.MustCompile(`^gpt-image-[0-9]+(\.[0-9]+)*(-(vip|flare|sunburst))?$`)
	grsaiNanoFamily = regexp.MustCompile(`^nano-banana(-([0-9]+(\.[0-9]+)*|fast|pro))?$`)
)

func GRSaiImageVariant(model string) string {
	switch {
	case grsaiGPTFamily.MatchString(model):
		return GRSaiImageGPT
	case grsaiNanoFamily.MatchString(model):
		return GRSaiImageNano
	}
	return ""
}

// GRSaiImageMicros applies the approved standard of 20,000 credits per CNY
// to both the catalog quote and usage.credits. Package discounts don't reprice
// a recorded invocation.
func GRSaiImageMicros(credits int64) (int64, bool) {
	const microsPerCredit = 1_000_000 / 20_000
	if credits <= 0 || credits > math.MaxInt64/microsPerCredit {
		return 0, false
	}
	return credits * microsPerCredit, true
}
