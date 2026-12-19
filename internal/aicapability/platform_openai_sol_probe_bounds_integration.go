//go:build integration

package aicapability

import (
	"testing"
	"time"
)

// Test-only issuer record from the isolated supplier fixture. Not generated
// from the token counter, any deployment flag, or genuine supplier prices.
// No main package can use this helper to approve a real wire.
const (
	SyntheticSolProbeProofVersion = "fixture-sol-immutable-deployment-v1"
	SyntheticSolProbeWireSHA      = "2138bc00da62db516341fd6bff8b30e6b8526e69cd9e672f74705f182eded8b9"
)

func SyntheticSolProbeReviewedBounds(t *testing.T, now time.Time) (OpenAITextProbeBounds, OpenAITextProbePrice) {
	if !testing.Testing() || t == nil {
		return OpenAITextProbeBounds{}, OpenAITextProbePrice{}
	}
	t.Helper()
	const model = "gpt-6.2-sol"
	// Source host is syntactically required by the regular tariff owner.
	// Values are deliberately synthetic; the URL is not used as evidence.
	price := OpenAITextProbePrice{Reference: "fixture-sol-price", Version: "fictional-supplier-price-version", Model: model,
		ServiceTier: "default", Source: "https://developers.openai.com/api/docs/models/gpt-6.2-sol", ValidFrom: now.Add(-time.Minute), ValidUntil: now.Add(15 * time.Minute),
		InputUSDMicros: 3_000_000, OutputUSDMicros: 11_000_000}
	key := openAIProbeContract{model: model, tier: "default", probe: OpenAITextProbeVersion, adapter: OpenAIRegisteredResponsesPolicy,
		serializer: openAIProbeSerializer, wireSHA: SyntheticSolProbeWireSHA, proof: SyntheticSolProbeProofVersion, priceUnits: openAIProbePriceUnits, output: OpenAITextProbeMaximumOutput}
	return OpenAITextProbeBounds{reviewed: map[openAIProbeContract]openAIProbeReview{key: {input: OpenAITextProbeMaximumInput, price: price}}}, price
}
