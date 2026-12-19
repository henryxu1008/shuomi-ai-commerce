package aicapability

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"math/big"
	"strings"
	"time"
)

const TextTestVersion = "platform-text-reply-test-v1"

// TextTestLimit returns micros of USD (OpenAI) or CNY (Beijing). The
// provider-wide minute allowance has no model-specific reduction. Neither
// this cap nor a family name admits a model without an exact price entry.
func TextTestLimit(provider, model string) int64 {
	switch provider {
	case "openai":
		id := strings.ToLower(model)
		if id == "gpt-5.4-mini" || strings.HasPrefix(id, "gpt-5.4-mini-") {
			return 240
		}
		return 10_000
	case "bailian":
		return 70_000
	}
	if p, ok := providerpreset.PlatformTextService(provider); ok {
		if p.Currency == "USD" {
			return 10_000
		}
		return 70_000
	}
	return 0
}

// TextTestEvidence freezes one explicit request. It never contains a prompt,
// response body, endpoint URL, credential, or an enterprise price publication.
type TextTestEvidence struct {
	RequestKey           string    `json:"requestKey"`
	Project              string    `json:"project"`
	OfferID              string    `json:"offerId"`
	CredentialRevision   int64     `json:"credentialRevision"`
	RegistrationRevision int64     `json:"registrationRevision"`
	Expires              time.Time `json:"expires"`
	InputMicros          int64     `json:"inputMicros"`
	OutputMicros         int64     `json:"outputMicros"`
	CachedMicros         int64     `json:"cachedMicros"`
	WorstMicros          int64     `json:"worstMicros"`
	InputCount           int64     `json:"inputCount,omitempty"`
	CachedTokens         int64     `json:"cachedTokens,omitempty"`
	ReplyOK              bool      `json:"replyOK,omitempty"`
}

// One UUID has a single global claim, even if another target or payer is supplied.
func TextTestInvocationID(key string) string {
	return ScopedCommandID("pv-", TextTestVersion, "platform", "text-test", key)
}

func TextTestAccount(provider string) string {
	switch provider {
	case "openai":
		return OpenAITextProbeAccount
	case "bailian":
		return "bailian-platform-text-probe-conservative-payer-v1"
	}
	if _, ok := providerpreset.PlatformTextService(provider); ok {
		return provider + "-platform-text-probe-payer-v1"
	}
	return ""
}

// TextTestCost rounds once, in micros of the original currency. An absent
// cache discount charges ordinary input. Cached tokens are a subset of input.
func TextTestCost(input, output, cached, inputMicros, outputMicros, cachedMicros int64) (int64, bool) {
	if input < 0 || output < 0 || cached < 0 || cached > input || inputMicros <= 0 || outputMicros <= 0 || cachedMicros < 0 || cachedMicros > inputMicros {
		return 0, false
	}
	if cachedMicros == 0 {
		cachedMicros = inputMicros
	}
	cost := new(big.Int).Mul(big.NewInt(input-cached), big.NewInt(inputMicros))
	cost.Add(cost, new(big.Int).Mul(big.NewInt(cached), big.NewInt(cachedMicros)))
	cost.Add(cost, new(big.Int).Mul(big.NewInt(output), big.NewInt(outputMicros)))
	cost.Add(cost, big.NewInt(999999)).Quo(cost, big.NewInt(1_000_000))
	if !cost.IsInt64() {
		return 0, false
	}
	return cost.Int64(), true
}
