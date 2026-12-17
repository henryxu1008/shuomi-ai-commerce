//go:build integration

package aicapability

import (
	"testing"
	"time"
)

// SyntheticOpenAIProbeBounds pins only the three loopback TLS fixture requests.
// A normal server never links this constructor, even integration binaries
// outside go test cannot acquire entries, and no global registry is changed.
func SyntheticOpenAIProbeBounds(t *testing.T) OpenAITextProbeBounds {
	if !testing.Testing() || t == nil {
		return OpenAITextProbeBounds{}
	}
	t.Helper()
	records := map[openAIProbeContract]openAIProbeReview{}
	now := time.Now().UTC()
	for model, digest := range map[string]string{
		"fixture-probe-output-A":      "fd3b769d251a6318c5c8e873c99a48d76acb9bd879bf53a6dd26ce03b00ef20d",
		"fixture-probe-missing-usage": "ea68209c85ecfdfd79d36b739a48f950f230ad7d3ec1f5cf813f38d3de00f5f4",
		"fixture-probe-other-account": "ec67ddcddd1c8d1034ef64d4ef8adc1d976ece76fca18b2b147794699535a9b2",
	} {
		records[openAIProbeContract{model: model, tier: "default", probe: "openai-platform-responses-text-v1",
			adapter: "openai-responses-standard-text-v1", serializer: "openai-go/v3:responses.ResponseNewParams:json-v1", wireSHA: digest, proof: "synthetic-wire-bound-v1", output: 32,
			priceUnits: "USD-micros-per-million:uncached-input+all-output:v1"}] = openAIProbeReview{
			input: 64, price: OpenAITextProbePrice{
				Reference: "synthetic-verified-reference-v1", Version: "supplier-rate-v1", Model: model, ServiceTier: "default",
				Source: "https://developers.openai.com/api/docs/pricing", ValidFrom: now.Add(-24 * time.Hour), ValidUntil: now.Add(24 * time.Hour),
				InputUSDMicros: 1_000_000, OutputUSDMicros: 2_000_000,
			},
		}
	}
	return OpenAITextProbeBounds{reviewed: records}
}
