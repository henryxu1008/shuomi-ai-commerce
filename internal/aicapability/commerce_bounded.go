package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"strings"
	"time"
)

const CommerceExecutionBoundedV1 = "commerce-bounded-text-v1"
const CommerceBoundedCapacityV1 = "commerce-local-envelope-v1"

// For protocols without a Count endpoint we never advertise an inferred
// context window. This is the local request envelope inside the price tier.
func NewBoundedCommerceCapacity(provider, channel, model, endpointDigest, inferenceDigest, currency, sourceSHA string, maxInput int64, at time.Time) CommerceModelCapacity {
	// Some price publications expose the smaller of a prompt cap and a
	// shared context window. Never add an output allowance to that value.
	input := min(maxInput, 1<<20)
	return CommerceModelCapacity{
		Version: CommerceBoundedCapacityV1, Provider: provider, Channel: channel, PublicModel: model, Snapshot: model,
		EndpointDigest: endpointDigest, InferenceDigest: inferenceDigest, Currency: currency, SourceSHA: sourceSHA,
		InputTokens: input, OutputTokens: min(input, 4096), ContextTokens: input, ObservedAt: at.Unix(), ValidUntil: at.Add(CommerceModelCapacityLifetime).Unix(),
	}
}

func (c CommerceModelCapacity) Bounded() bool {
	if c.Version != CommerceBoundedCapacityV1 || !ValidRegisteredPlatformTextModel(c.PublicModel) || c.PublicModel != c.Snapshot ||
		c.InputTokens < CommerceActionTestInput+CommerceActionTestOutput || c.InputTokens > 1<<20 || c.OutputTokens != min(c.InputTokens, 4096) || c.ContextTokens != c.InputTokens ||
		c.PriceDocumentSHA != "" || c.ModelCardSHA != "" || !validTextDigest(c.SourceSHA) || !validTextDigest(c.EndpointDigest) || !validTextDigest(c.InferenceDigest) ||
		c.ObservedAt <= 0 || c.ValidUntil <= c.ObservedAt || c.ValidUntil-c.ObservedAt > int64(CommerceModelCapacityLifetime/time.Second) {
		return false
	}
	if c.Provider == "bailian" {
		return c.Currency == "CNY" && (c.Channel == providerpreset.PlatformBailianTextSetup && c.EndpointDigest == c.InferenceDigest ||
			c.Channel == "enterprise-bailian-beijing-catalog-v1" && c.EndpointDigest != c.InferenceDigest)
	}
	d, ok := providerpreset.PlatformTextProfile(c.Channel)
	ep := sha256.Sum256([]byte(d.BaseURL()))
	return ok && d.SupportsBoundedCommerce() && d.BillingService == c.Provider && d.Currency == c.Currency && c.EndpointDigest == hex.EncodeToString(ep[:]) && c.EndpointDigest == c.InferenceDigest &&
		(d.Protocol != "google-generate-content" || !strings.ContainsAny(c.PublicModel, "/:"))
}

func (c CommerceModelCapacity) TextAdapter() (string, string) {
	if c.Provider == "bailian" {
		return "openai-compatible", PlatformBailianTextPolicy
	}
	d, _ := providerpreset.PlatformTextProfile(c.Channel)
	return d.Protocol, PlatformPresetTextPolicy
}

func (p ModelProfile) BoundedCommerceAction() bool {
	return p.CommerceExecutionVersion == CommerceExecutionBoundedV1 && p.CountedCommerceAction()
}

func (p ModelProfile) boundedCommerceShape() bool {
	e := p.OwnedCommerceAction
	c := e.Capacity
	adapter, policy := c.TextAdapter()
	if p.CommerceExecutionVersion != CommerceExecutionBoundedV1 || !c.Bounded() || !e.Valid() || p.CommerceDecisionEvidence != "" || p.hasOwnedTextBinding() ||
		p.ModelID != c.Snapshot || p.ProviderID != c.Provider || p.EndpointIdentityDigest != c.EndpointDigest || p.AdapterKind != adapter ||
		p.AdapterPolicyVersion != policy || p.UsageMappingVersion != ReferenceTextTotalsV1 || !IsScopedCommandID("uc-", p.ConnectionID) ||
		p.MaximumPromptTokens < 1 || p.MaximumPromptTokens > c.InputTokens || p.MaximumCompletionTokens < 16 || p.MaximumCompletionTokens > c.OutputTokens ||
		p.MaximumOutputBytes > 64<<10 || p.ImagePromptTokenEstimate != 0 {
		return false
	}
	if p.BillingMode == ModelUsageOnly {
		return c.Channel != providerpreset.PlatformBailianTextSetup &&
			IsScopedCommandID("um-commerce-", p.ClientName) && p.PlatformTextLimits == (TextPurposeSpendLimits{})
	}
	t := p.OfficialTariff
	if p.BillingMode != ModelPlatformPoints || !(p.PlatformBailianShape() || p.PlatformPresetShape()) ||
		!t.Valid() || t.Channel != c.Channel || t.Currency != c.Currency || t.Model != p.ModelID || t.WireModel != "" || t.UsageVersion != p.UsageMappingVersion ||
		t.Rates != (OfficialModelRates{InputText: e.InputMicros, OutputText: e.OutputMicros}) || p.PlatformTextLimits.MaximumCostMicros <= 0 || p.PlatformTextLimits.MaximumMicropoints < 0 {
		return false
	}
	in, out, version := e.InputMicros, e.OutputMicros, t.PriceVersion
	if t.Currency == "CNY" {
		var ok bool
		in, out, ok = CommerceUSDRates(in, out, p.CommerceFXMicros)
		if !ok || !validTextFact(p.CommerceFXVersion, 128) {
			return false
		}
		version = CommerceCostVersion(c.Provider, p.ConnectionID, t.PriceVersion, p.CommerceFXVersion)
	}
	return p.InputMicrosPerMillion == in && p.OutputMicrosPerMillion == out && p.CostPricingVersion == version
}

func CommerceUSDRates(input, output, fxMicros int64) (int64, int64, bool) {
	if input <= 0 || input > 1e12 || output <= 0 || output > 1e12 || fxMicros <= 0 || fxMicros > 1e12 {
		return 0, 0, false
	}
	ceil := func(x int64) int64 { return (x*1_000_000 + fxMicros - 1) / fxMicros }
	in, out := ceil(input), ceil(output)
	return in, out, in <= 1e12 && out <= 1e12
}

func CommerceCostVersion(provider, conn, price, fx string) string {
	scope := "preset-usd-budget-v1"
	if provider == "bailian" {
		scope = "bailian-usd-budget-v1"
	}
	return ScopedCommandID("cost-", scope, conn, price, fx)
}

func (p ModelProfile) CommerceUSDExchange() int64 {
	if p.CommerceExecutionVersion == CommerceExecutionBoundedV1 && p.OfficialTariff.Currency == "CNY" {
		return p.CommerceFXMicros
	}
	return p.OfficialTariff.CNYMicrosPerCurrencyUnit
}

func BoundedCommerceSystem(system string) string {
	return system + "\n仅输出符合以下 JSON Schema 的一个 JSON 对象，不要输出解释和代码围栏。\n" + CommerceDecisionFormatV2
}
