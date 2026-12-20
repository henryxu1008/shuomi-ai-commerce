package aicapability

import (
	"math/big"
	"strings"
	"unicode"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

const (
	PresetImageItemsV1  = "preset-image-items-v1"
	PresetImageTokensV1 = "preset-image-tokens-v1"
)

// PresetImage is the comparable, server-only single-operation quote.
// It contains neither a user URL nor a credential. Never accept it as input.
type PresetImage struct {
	Provider, Model, Ability, Variant, Route string
	Rates                                    OfficialModelRates
	Bound                                    BillableModelUsage
}

func PresetImageProvider(provider string) bool {
	switch provider {
	case "google", "openrouter", "grsai", "minimax", "volcengine", "zhipu", "siliconflow":
		return true
	}
	return false
}
func (p PresetImage) Matches(provider, model, ability string) bool {
	return p.Valid() && p.Provider == provider && p.Model == model && p.Ability == ability
}
func (p OfficialModelTariff) IsPresetImage() bool {
	return p.UsageVersion == PresetImageItemsV1 || p.UsageVersion == PresetImageTokensV1
}
func (b OfficialModelBilling) ImageTerms(provider, ability string) PresetImage {
	return PresetImage{Provider: provider, Model: b.OfficialTariff.Model, Ability: ability, Variant: b.ImageVariant, Route: b.ImageRoute, Rates: b.OfficialTariff.Rates, Bound: b.UsageBound}
}

// ObservedCost requires the provider's actual charge for direct-cost
// protocols. Output counts alone are only usable to estimate their price.
func (p PresetImage) ObservedCost(u BillableModelUsage) (int64, bool) {
	if (p.Provider == "openrouter" || p.Provider == "grsai") && u.ImageCostMicros <= 0 {
		return 0, false
	}
	return p.Cost(u)
}

func (p PresetImage) Deliverable(u BillableModelUsage) bool {
	if _, ok := p.ObservedCost(u); !ok {
		return false
	}
	if u.MappingVersion == PresetImageItemsV1 {
		return u.OutputImageItems == 1 && u.InputImage == p.Bound.InputImage
	}
	return u.OutputImage > 0 && u.InputText > 0
}
func (u BillableModelUsage) TokenTotals() (int64, int64) {
	if u.MappingVersion == PresetImageItemsV1 {
		return 0, 0
	}
	return u.InputText + u.InputImage, u.OutputImage + u.OutputText
}
func (p PresetImage) Currency() string {
	profile, _ := providerpreset.PlatformTextService(p.Provider)
	return profile.Currency
}
func (p PresetImage) Valid() bool {
	if !ValidRegisteredPlatformTextModel(p.Model) || p.Ability != "generation" && p.Ability != "editing" || p.Route != "" && p.Provider != "openrouter" {
		return false
	}
	token := false
	switch p.Provider {
	case "google":
		if p.Variant != "google-1k" {
			return false
		}
		token = true
	case "minimax":
		if p.Variant != "minimax-h3-v1" {
			return false
		}
		token = true
	case "openrouter":
		a, b, ok := strings.Cut(p.Route, "|")
		if p.Variant != "router-1k" || !ok || !ValidRegisteredPlatformTextModel(a) || b == "" || len(p.Route) > 128 || strings.Contains(b, "|") || strings.IndexFunc(p.Route, unicode.IsControl) >= 0 {
			return false
		}
	case "grsai":
		if p.Variant == "" || p.Variant != providerpreset.GRSaiImageVariant(p.Model) {
			return false
		}
	case "volcengine":
		if p.Variant != "ark-single-v1" && p.Variant != "ark-paid-input-v1" {
			return false
		}
	case "zhipu":
		if p.Variant != "bigmodel-image-v1" || p.Ability != "generation" {
			return false
		}
	case "siliconflow":
		if p.Variant != "siliconflow-image-v1" {
			return false
		}
	default:
		return false
	}
	u, r := p.Bound, p.Rates
	if p.Variant == "ark-paid-input-v1" {
		return p.Ability == "editing" && r.InputImage > 0 && r.InputImage <= 1e12 && r.OutputImagePerItem > 0 && r.OutputImagePerItem <= 1e12 && r == (OfficialModelRates{OutputImagePerItem: r.OutputImagePerItem, InputImage: r.InputImage}) && u == (BillableModelUsage{MappingVersion: PresetImageItemsV1, Complete: true, OutputImageItems: 1, InputImage: 1})
	}
	if !token {
		return r.OutputImagePerItem > 0 && r.OutputImagePerItem <= 1e12 && r == (OfficialModelRates{OutputImagePerItem: r.OutputImagePerItem}) && u == (BillableModelUsage{MappingVersion: PresetImageItemsV1, Complete: true, OutputImageItems: 1})
	}
	return u.MappingVersion == PresetImageTokensV1 && u.Validate() == nil && u.InputText > 0 && u.OutputImage > 0 &&
		r.InputText > 0 && r.OutputImage > 0 && r.InputImage >= 0 && r.OutputText >= 0 && r.InputText <= 1e12 && r.OutputImage <= 1e12 && r.InputImage <= 1e12 && r.OutputText <= 1e12 &&
		(r.InputImage > 0 || u.InputImage == 0) && (r.OutputText > 0 || u.OutputText == 0) && r == (OfficialModelRates{InputText: r.InputText, InputImage: r.InputImage, OutputText: r.OutputText, OutputImage: r.OutputImage})
}
func (p PresetImage) Cost(u BillableModelUsage) (int64, bool) {
	if !p.Valid() || u.MappingVersion != p.Bound.MappingVersion || u.Validate() != nil {
		return 0, false
	}
	if u.ImageCostMicros != 0 {
		return u.ImageCostMicros, ((p.Provider == "openrouter" || p.Provider == "grsai" && u.ImageCostMicros%50 == 0) && u.InputImage == 0) && u.ImageCostMicros > 0
	}
	r := p.Rates
	if u.MappingVersion == PresetImageItemsV1 {
		if u.InputImage != p.Bound.InputImage {
			return 0, false
		}
		r.InputImage *= 1_000_000
	}
	cost := big.NewInt(999999)
	for _, pair := range [][2]int64{{r.InputText, u.InputText}, {r.InputImage, u.InputImage}, {r.OutputText, u.OutputText}, {r.OutputImage, u.OutputImage}, {r.OutputImagePerItem * 1_000_000, u.OutputImageItems}} {
		if pair[1] > 0 && pair[0] <= 0 {
			return 0, false
		}
		cost.Add(cost, new(big.Int).Mul(big.NewInt(pair[0]), big.NewInt(pair[1])))
	}
	cost.Quo(cost, big.NewInt(1_000_000))
	return cost.Int64(), cost.Sign() > 0 && cost.IsInt64()
}
