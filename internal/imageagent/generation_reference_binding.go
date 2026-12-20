package imageagent

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// ErrReferenceImageBindingStopped is a definite before-send refusal, never an
// ambiguous transaction outcome. Existing-key reads and finalization remain open.
var ErrReferenceImageBindingStopped = errors.New("reference image binding stopped after observed overage")

type PlatformProductImageStopReader interface {
	PlatformProductImageDispatchStopped(context.Context, GenerationIntent) (bool, error)
}

func (i GenerationIntent) ReferenceImageBindingDigest() string {
	if owner := i.OpenAIImageOwner(); owner != "" {
		// All revisions and both image operations share the same key payer.
		return generationHash([]string{i.Protocol, owner, i.ConnectionID})
	}
	if !i.Billing.OfficialTariff.IsReferenceImageEstimate() {
		return ""
	}
	if d.IsPlatformProductImageRouteReference(i.RouteReference) {
		billing := i.Billing
		billing.OfficialTariff.PriceVersion = ""
		billing.OfficialTariff.FXVersion = ""
		return generationHash(struct {
			Provider, Model, Protocol, Route string
			Billing                          ImageBilling
		}{i.Provider, i.Model, i.Protocol, i.RouteReference, billing})
	}
	return generationHash(struct {
		Tenant, Provider, Model, Protocol, Route, Credential, Configuration string
		Billing                                                             ImageBilling
	}{i.Identity.TenantID, i.Provider, i.Model, i.Protocol, i.RouteReference, i.CredentialReference, i.ConfigurationVersion, i.Billing})
}

// ProjectReferenceImageCost only projects the original committed ledger amount
// for budget accounting/display; it cannot debit, reserve or finalize resources.
func (f GenerationFact) ProjectReferenceImageCost(receipt SlotUsageReceipt) (SlotUsageReceipt, error) {
	if !f.Intent.imageQuote().UsesEstimatedImageCost() {
		return receipt, nil
	}
	if f.Validate() != nil || f.State != GenerationSucceeded || f.Settlement.State != "committed" {
		return receipt, ErrRevisionConflict
	}
	receipt.Actual.CostMicros = aicapability.ReferenceImageCNYMicros(f.Settlement.Points)
	receipt.CostBasis = UsageCostReferenceEstimate
	return receipt, nil
}
