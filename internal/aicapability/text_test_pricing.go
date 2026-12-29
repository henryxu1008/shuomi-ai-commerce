package aicapability

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"math/big"
	"strings"
	"time"
)

const TextTestVersion = "platform-text-reply-test-v1"

const QwenImageCountV1 = "qwen-image-count-v1"

const OpenAIImageTestOverrun = "probe_image_budget_exceeded"

const (
	OwnedTextTestVersion                       = "enterprise-text-reply-test-v1"
	OperationOwnedTextVerification  Operation  = "enterprise_text_verification"
	CapabilityOwnedTextVerification Capability = "enterprise.text_verification"
	// This is a model protocol test, not a business task or a capacity grant.
	CommerceActionTestAbility        = "commerce-action-v1"
	OwnedCommerceActionTestPolicy    = "enterprise-commerce-action-test-v1"
	PlatformCommerceActionTestPolicy = "platform-commerce-action-test-v2"
	CommerceActionTestInput          = 2048
	CommerceActionTestOutput         = 256
)

// OwnedTextTestEvidence holds the model and origin facts, never an offer
// or an enterprise tariff. The enclosing field identifies the payer.
// The original registered origin remains on the enclosing evidence. Beijing
// generation uses a separately derived path on that same workspace host.
type OwnedTextTestEvidence struct {
	Template         string                `json:"template"`
	InferenceSHA     string                `json:"inferenceSha"`
	Snapshot         string                `json:"snapshot,omitempty"`
	MaxInput         int64                 `json:"maxInput"`
	SourceSHA        string                `json:"sourceSha"`
	CommerceCapacity CommerceModelCapacity `json:"commerceCapacity,omitzero"`
}

func OwnedTextTestInvocationID(org, key string) string {
	return ScopedCommandID("pv-", OwnedTextTestVersion, org, "text-test", key)
}

func OwnedTextTestAccount(org, provider string) string {
	return ScopedCommandID("owned-payer-", OwnedTextTestVersion, org, provider, "rolling-minute")
}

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

// TestAbilityLimit is in micros of the provider's currency. A missing ability
// denotes the original text probe. Only text uses the lower fixed-Mini cap.
// A nonzero budget never implies that a protocol or a rate is available.
func TestAbilityLimit(provider, model, ability string) int64 {
	switch ability {
	case "":
		return TextTestLimit(provider, model)
	case "vision":
		return TextTestLimit(provider, "")
	case CommerceActionTestAbility, CommerceActionTestAbilityV2:
		if ability == CommerceActionTestAbilityV2 || provider == "openai" {
			return TextTestLimit(provider, "")
		}
	case "generation", "editing":
		return 10 * TextTestLimit(provider, "")
	}
	return 0
}

// VisionProbeInput is the reservation bound, not a prediction of usage.
// Only OpenAI has a pre-dispatch count of the exact body. Keep the previous
// ceiling when affordable and reserve all output tokens before counting.
func VisionProbeInput(provider string, inputRate, outputRate int64) int64 {
	switch provider {
	case "openai":
		const maxInput = 4096
		budget := TestAbilityLimit(provider, "", "vision") * 1_000_000
		if inputRate <= 0 || outputRate <= 0 || outputRate > budget/32 {
			return 0
		}
		return min(maxInput, (budget-outputRate*32)/inputRate)
	case "bailian":
		return 4096
	case "google":
		// A 256px square fits a single tile. The default Gemini 3/4
		// media resolution uses 1120 tokens, earlier versions use 258.
		return 2048
	case "anthropic":
		// Fixed 256px swatch: 100 Claude 28px patches and text framing.
		return 1024
	default:
		// Retain the full image allowance without a verified smaller bound.
		return 4096
	}
}

// TextTestEvidence freezes one explicit request. It never contains a prompt,
// response body, endpoint URL, credential, or an enterprise price publication.
type TextTestEvidence struct {
	PresetImage          PresetImage            `json:"presetImage,omitzero"`
	RequestKey           string                 `json:"requestKey"`
	Project              string                 `json:"project"`
	OfferID              string                 `json:"offerId"`
	CredentialRevision   int64                  `json:"credentialRevision"`
	RegistrationRevision int64                  `json:"registrationRevision"`
	Expires              time.Time              `json:"expires"`
	InputMicros          int64                  `json:"inputMicros"`
	OutputMicros         int64                  `json:"outputMicros"`
	CachedMicros         int64                  `json:"cachedMicros"`
	WorstMicros          int64                  `json:"worstMicros"`
	InputCount           int64                  `json:"inputCount,omitempty"`
	CachedTokens         int64                  `json:"cachedTokens,omitempty"`
	ReplyOK              bool                   `json:"replyOK,omitempty"`
	ResponseStatus       int                    `json:"responseStatus,omitempty"`
	ReturnedAt           time.Time              `json:"returnedAt,omitzero"`
	Owned                *OwnedTextTestEvidence `json:"owned,omitempty"`
	PlatformCommerce     *OwnedTextTestEvidence `json:"platformCommerce,omitempty"`
	// Exact published alias at the time of a structured platform text test.
	TextSnapshot   string             `json:"textSnapshot,omitempty"`
	VisionSnapshot string             `json:"visionSnapshot,omitempty"`
	Ability        string             `json:"ability,omitempty"`
	ImageMicros    int64              `json:"imageMicros,omitempty"`
	ImageSnapshot  string             `json:"imageSnapshot,omitempty"`
	ImageRates     OfficialModelRates `json:"imageRates,omitzero"`
}

// RejectedResponse applies only to validated response evidence. A refusal
// is not proof of zero cost. Keep its reservation for the whole window.
func (q *TextTestEvidence) RejectedResponse() bool {
	return q != nil && q.ResponseStatus >= 400 && q.ResponseStatus < 500
}

func (q *TextTestEvidence) ImageTest() bool {
	return q != nil && (q.Ability == "generation" || q.Ability == "editing")
}

// TestReceiptCost prices observed usage only, including chargeable failures.
// A token-priced Images receipt never uses the reservation as its cost.
func TestReceiptCost(f InvocationRecord) (int64, bool) {
	if !f.UsageKnown || f.BillableUsage == nil || f.PlatformVerification == nil || !f.PlatformVerification.Sent ||
		f.PlatformVerification.TextTest == nil || f.Outcome != InvocationSucceeded && f.Outcome != InvocationUsageObservedFailed {
		return 0, false
	}
	q := f.PlatformVerification.TextTest
	switch q.Ability {
	case "", "vision", CommerceActionTestAbility, CommerceActionTestAbilityV2:
		if q.ImageMicros != 0 || *f.BillableUsage != (BillableModelUsage{MappingVersion: ReferenceTextTotalsV1, Complete: true, InputText: int64(f.PromptTokens), OutputText: int64(f.CompletionTokens)}) {
			return 0, false
		}
		return TextTestCost(int64(f.PromptTokens), int64(f.CompletionTokens), q.CachedTokens, q.InputMicros, q.OutputMicros, q.CachedMicros)
	case "generation", "editing":
		if PresetImageProvider(f.ProviderID) {
			p, u := q.PresetImage, *f.BillableUsage
			in, out := u.TokenTotals()
			if !p.Matches(f.ProviderID, f.ModelID, q.Ability) || p.Currency() != f.Currency ||
				int64(f.PromptTokens) != in || int64(f.CompletionTokens) != out || f.TotalTokens != f.PromptTokens+f.CompletionTokens {
				return 0, false
			}
			return p.ObservedCost(u)
		}
		if f.ProviderID == "openai" && f.Currency == "USD" && q.ImageMicros == 0 && q.InputMicros == 0 && q.OutputMicros == 0 &&
			q.CachedMicros == 0 && q.CachedTokens == 0 && q.WorstMicros == TestAbilityLimit(f.ProviderID, f.ModelID, q.Ability) &&
			ValidRegisteredPlatformTextModel(q.ImageSnapshot) {
			u := *f.BillableUsage
			if int64(f.PromptTokens) != u.InputText+u.InputImage ||
				f.PromptTokens > 1<<30 || int64(f.CompletionTokens) != u.OutputImage ||
				int64(f.TotalTokens) != int64(f.PromptTokens)+int64(f.CompletionTokens) {
				return 0, false
			}
			return OpenAIImageCost(q.ImageRates, u)
		}
		if f.ProviderID == "bailian" && f.Currency == "CNY" && q.ImageMicros > 0 && q.ImageMicros == q.WorstMicros &&
			q.ImageMicros <= TestAbilityLimit(f.ProviderID, f.ModelID, q.Ability) &&
			q.InputMicros == 0 && q.OutputMicros == 0 && q.CachedMicros == 0 && q.CachedTokens == 0 &&
			f.PromptTokens == 0 && f.CompletionTokens == 0 && f.TotalTokens == 0 &&
			*f.BillableUsage == (BillableModelUsage{MappingVersion: QwenImageCountV1, Complete: true, OutputImageItems: 1}) {
			return q.ImageMicros, true
		}
	}
	return 0, false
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
