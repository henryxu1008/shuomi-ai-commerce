package aicapability

const (
	OpenAIRegisteredResponsesPolicy = "openai-responses-standard-text-v1"
	// This names the serialization contract, not just the SDK dependency.
	// The digest must also match the exact bytes produced by the installed SDK.
	openAIProbeSerializer = "openai-go/v3:responses.ResponseNewParams:json-v1"
	// Cost charges full (uncached) input and all output, including reasoning.
	openAIProbePriceUnits = "USD-micros-per-million:uncached-input+all-output:v1"
)

type openAIProbeContract struct {
	model, tier, probe, adapter, serializer, wireSHA, proof, priceUnits string
	output                                                              int64
}

// OpenAITextProbeBounds is server-owned, never populated from deployment JSON.
// Each entry requires an immutable model and a reviewed full input ceiling
// including provider framing. Neither a successful sample nor the body length
// is such a proof. No production entry currently meets the 128-token ceiling.
type OpenAITextProbeBounds struct {
	reviewed map[openAIProbeContract]openAIProbeReview
}

type openAIProbeReview struct {
	input int64
	price OpenAITextProbePrice
}

// ReviewedRate returns a copy of the supplier evidence for this exact
// request. A source URL or a version in a deployment grant is not evidence.
func (b OpenAITextProbeBounds) ReviewedRate(model, tier, wireSHA, proof string, input, output int64) (OpenAITextProbePrice, bool) {
	if input <= 0 || input > OpenAITextProbeMaximumInput || output < 16 || output > OpenAITextProbeMaximumOutput || tier != "default" {
		return OpenAITextProbePrice{}, false
	}
	key := openAIProbeContract{model: model, tier: tier, probe: OpenAITextProbeVersion, adapter: OpenAIRegisteredResponsesPolicy,
		serializer: openAIProbeSerializer, wireSHA: wireSHA, proof: proof, output: output, priceUnits: openAIProbePriceUnits}
	review, ok := b.reviewed[key]
	if !ok || review.input != input || review.price.Model != model || review.price.ServiceTier != tier || !review.price.Valid() {
		return OpenAITextProbePrice{}, false
	}
	return review.price, true
}

// MatchesReviewed permits a narrower validity window only. Compare the
// complete remainder, including both integer rates, source and evidence IDs.
func (p OpenAITextProbePrice) MatchesReviewed(reviewed OpenAITextProbePrice) bool {
	if !p.Valid() || !reviewed.Valid() || p.ValidFrom.Before(reviewed.ValidFrom) || p.ValidUntil.After(reviewed.ValidUntil) {
		return false
	}
	p.ValidFrom, p.ValidUntil = reviewed.ValidFrom, reviewed.ValidUntil
	return p == reviewed
}
