package aicapability

const (
	OpenAIRegisteredResponsesPolicy = "openai-responses-standard-text-v1"
	// This names the serialization contract, not just the SDK dependency.
	// The digest must also match the exact bytes produced by the installed SDK.
	openAIProbeSerializer = "openai-go/v3:responses.ResponseNewParams:json-v1"
)

type openAIProbeContract struct {
	model, tier, probe, adapter, serializer, wireSHA, proof string
	output                                                  int64
}

// OpenAITextProbeBounds is server-owned, never populated from deployment JSON.
// Each entry requires an immutable model and a reviewed full input ceiling
// including provider framing. Neither a successful sample nor the body length
// is such a proof. No production entry currently meets the 128-token ceiling.
type OpenAITextProbeBounds struct {
	reviewed map[openAIProbeContract]int64
}

func (b OpenAITextProbeBounds) Covers(model, tier, wireSHA, proof string, input, output int64) bool {
	if input <= 0 || input > OpenAITextProbeMaximumInput || output < 16 || output > OpenAITextProbeMaximumOutput || tier != "default" {
		return false
	}
	key := openAIProbeContract{model: model, tier: tier, probe: OpenAITextProbeVersion, adapter: OpenAIRegisteredResponsesPolicy,
		serializer: openAIProbeSerializer, wireSHA: wireSHA, proof: proof, output: output}
	bound, ok := b.reviewed[key]
	return ok && bound == input
}
