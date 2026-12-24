package routeconfig

import (
	"context"
	"slices"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// The catalog receives only the already-selected, currently admitted base. It
// cannot choose another account, credential, payer or model for this purpose.
type commerceDecisionCatalog interface {
	QualifyCommerceDecision(context.Context, string, ModelQualification) (ModelQualification, error)
}

func (s *SharedModelService) qualifyCommerceDecision(ctx context.Context, org string, base ModelQualification) (ModelQualification, error) {
	c, ok := s.Catalog.(commerceDecisionCatalog)
	if !ok || !slices.Contains(s.EnabledPurposes(org), string(ai.OperationCommerceGoalDecision)) {
		base.Ready, base.Reason = false, "OPEN_CONSUMER_MISSING"
		return base, nil
	}
	q, err := c.QualifyCommerceDecision(ctx, org, base)
	if err != nil {
		return ModelQualification{}, err
	}
	if q.OrganizationID != org || q.Reference != base.Reference || q.Category != ModelCategoryText || q.CredentialOwner != base.CredentialOwner ||
		q.Source != base.Source || q.Model != base.Model || q.Channel != base.Channel || q.Price != base.Price {
		return ModelQualification{}, ErrInvalid
	}
	if q.Ready {
		p := q.TextProfiles[string(ai.OperationCommerceGoalDecision)]
		if base.Text == nil || p.ModelID != q.Model || p.ClientName != q.Reference.ID || p.ConnectionID != base.Text.ConnectionID ||
			p.CredentialVersion != base.Text.CredentialVersion || p.EndpointIdentityDigest != base.Text.EndpointIdentityDigest ||
			p.OfficialTariff != q.Price || p.BillingMode != base.Text.BillingMode || !p.CommerceDecisionShape() || p.Validate() != nil || !ValidFact(q.BoundEvidenceVersion, 128) {
			q.Ready, q.Reason = false, "MODEL_EVIDENCE_MISSING"
		}
	}
	return q, nil
}

// CommerceDecisionRoute re-reads the sole enterprise selection and its
// qualification. Call again immediately before binding/sending; compare the
// digest to the frozen one. This never resolves credential material.
func (s *SharedModelService) CommerceDecisionRoute(ctx context.Context, org string) (ModelQualification, string, error) {
	q, rev, err := s.ReadModelPurpose(ctx, org, ai.OperationCommerceGoalDecision, "")
	if err == nil && q.CommerceConfiguration != nil {
		return q, "", ErrNeedsConfiguration
	}
	return q, rev, err
}
