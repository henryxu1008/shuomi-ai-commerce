package aicapability

import "math/big"

const OpenAIImageTokensV1 = "openai-image-low-tokens-v1"
const OpenAIImageMaxMicropoints int64 = 70_000_000

// Preflight estimate only. The provider does not offer a hard spending
// ceiling. Reserve the approved amount and retain actual usage on overage.
func OpenAIImageEstimate(editing bool) BillableModelUsage {
	u := BillableModelUsage{Complete: true, MappingVersion: OpenAIImageTokensV1, InputText: 4096, OutputImage: 1024}
	if editing {
		u.InputImage = 4096
	}
	return u
}

func validImageRates(r OfficialModelRates) bool {
	return r.InputText > 0 && r.InputImage > 0 && r.OutputImage > 0 && r.InputText <= 1e12 && r.InputImage <= 1e12 && r.OutputImage <= 1e12 &&
		r == (OfficialModelRates{InputText: r.InputText, InputImage: r.InputImage, OutputImage: r.OutputImage})
}

// OpenAIImageCost rounds once to micro-USD. The platform settlement uses
// the original partitions with the frozen exchange rate (no double rounding).
func OpenAIImageCost(r OfficialModelRates, u BillableModelUsage) (int64, bool) {
	if !validImageRates(r) || u.MappingVersion != OpenAIImageTokensV1 || u.Validate() != nil {
		return 0, false
	}
	sum := big.NewInt(999999)
	for _, pair := range [][2]int64{{r.InputText, u.InputText}, {r.InputImage, u.InputImage}, {r.OutputImage, u.OutputImage}} {
		sum.Add(sum, new(big.Int).Mul(big.NewInt(pair[0]), big.NewInt(pair[1])))
	}
	sum.Quo(sum, big.NewInt(1_000_000))
	return sum.Int64(), sum.IsInt64() && sum.Sign() > 0
}

func (p OfficialModelTariff) validLowImageTariff() bool {
	return p.UsageVersion == OpenAIImageTokensV1 && p.Channel == "openai-direct" && p.Currency == "USD" &&
		p.UnitVersion == AIPointMicrounitV1 && validTextFact(p.PriceVersion, 128) && ValidRegisteredPlatformTextModel(p.Model) && ValidRegisteredPlatformTextModel(p.WireModel) && validImageRates(p.Rates)
}

// An owned account carries the USD measurement data without any point tariff.
func (b OfficialModelBilling) ValidOwnedOpenAIImage(model string, editing bool) bool {
	p := b.OfficialTariff
	if !p.validLowImageTariff() || p.FXVersion != "" || p.CNYMicrosPerCurrencyUnit != 0 || p.Model != model || !validTextFact(b.BoundEvidenceVersion, 128) || b.UsageBound != OpenAIImageEstimate(editing) || b.ReferenceEstimate != (ReferenceImageEstimate{}) {
		return false
	}
	estimate, ok := OpenAIImageCost(p.Rates, b.UsageBound)
	return ok && estimate <= TestAbilityLimit("openai", model, "generation")
}
