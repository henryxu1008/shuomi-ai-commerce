package routeconfig

import (
	"context"
	"slices"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

type visionCatalog interface {
	VisionChoices(context.Context, string, string, bool) ([]ModelQualification, error)
}

// The same credential-bound proof identifies the enterprise default and
// explicit overrides. A proof never adds a consumer to TextProfiles.
func (s *SharedModelService) visionChoices(ctx context.Context, org, binding string, refresh bool) ([]ModelQualification, error) {
	c, ok := s.Catalog.(visionCatalog)
	if !ok {
		return nil, nil
	}
	raw, err := c.VisionChoices(ctx, org, binding, refresh)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var eligible []ModelQualification
	for _, row := range raw {
		ref := row.Reference
		conn := chatVisionConnection(ref)
		if !validReference(ref) || conn == "" || seen[ref.ID] {
			return nil, ErrUnavailable
		}
		seen[ref.ID] = true
		q, e := validateModelQualification(org, ModelCategoryMultimodal, ref, row, nil)
		if e != nil {
			return nil, e
		}
		if !q.Ready {
			continue
		}
		if q.Text == nil || q.Text.ConnectionID != conn || q.Text.ClientName != ref.ID ||
			(q.Source == "enterprise") != ai.IsScopedCommandID("um-vision-", ref.ID) || len(q.TextProfiles) == 0 {
			return nil, ErrUnavailable
		}
		eligible = append(eligible, q)
	}
	return eligible, nil
}

func (s *SharedModelService) visionQualification(ctx context.Context, org string, ref ModelBindingReference, refresh bool) (ModelQualification, error) {
	rows, e := s.visionChoices(ctx, org, ref.ID, refresh)
	if e != nil {
		return ModelQualification{}, e
	}
	for _, q := range rows {
		if q.Reference == ref {
			return q, nil
		}
	}
	// Never disclose a withdrawn registration or substitute a newer grant.
	return ModelQualification{OrganizationID: org, Category: ModelCategoryMultimodal, Reference: ref, Channel: "UNKNOWN", Model: "UNKNOWN", Reason: "MODEL_EVIDENCE_MISSING"}, nil
}

// DefaultOption exposes no credential, endpoint, user or organization id.
func (q ModelQualification) DefaultOption() ModelOption {
	m := ModelOption{Category: q.Category, Reference: q.Reference, Channel: q.Channel, Model: q.Model, Ready: q.Ready, Reason: q.Reason, ChannelName: q.ChannelName}
	if q.Price.Valid() {
		price := q.Price
		m.Price = &price
	}
	if q.Category == ModelCategoryMultimodal && chatVisionConnection(q.Reference) != "" && q.Ready && q.Text != nil {
		m.Source, m.SourceVersion, m.BillingMode = q.Source, q.SourceVersion, q.Text.BillingMode
		m.Quote, _ = q.visionQuote()
	}
	return m
}

func (q ModelQualification) visionQuote() (string, error) {
	if !q.Ready || q.Category != ModelCategoryMultimodal || chatVisionConnection(q.Reference) == "" {
		return "", ErrNeedsConfiguration
	}
	return sharedDigest(struct {
		Org, Proof, Profile, Source, Version string
		Ref                                  ModelBindingReference
		Price                                ai.OfficialModelTariff
		Limits                               map[string]ai.TextPurposeSpendLimits
		Profiles                             map[string]ai.ModelProfile
	}{q.OrganizationID, q.BoundEvidenceVersion, q.ProfileVersion, q.Source, q.SourceVersion, q.Reference, q.Price, q.TextPurposeSpendLimits, q.TextProfiles})
}

func (s *SharedModelService) Options(ctx context.Context, org string) ([]ModelOption, error) {
	if s == nil || s.Catalog == nil || ctx == nil || ctx.Err() != nil || !ValidFact(org, 128) {
		return nil, ErrUnavailable
	}
	base, err := s.Catalog.Options(ctx, org)
	if err != nil {
		return nil, err
	}
	rows, err := s.visionChoices(ctx, org, "", true)
	if err != nil {
		return nil, err
	}
	out := slices.Clip(base)
	for _, q := range rows {
		out = append(out, q.DefaultOption())
	}
	return out, nil
}

func (in SharedModelInput) changedVision(prior *SharedModelSelection) bool {
	ref := in.Selection.Multimodal
	return chatVisionConnection(ref) != "" && (prior == nil || prior.Multimodal != ref)
}

// A dedicated publication rechecks the original proof after acquiring the
// same channel lock used by rotation and revocation. No provider I/O here.
func (in SharedModelInput) CheckVision(prior *SharedModelSelection, preview SharedModelPreview) error {
	if !in.changedVision(prior) {
		if in.VisionQuote != "" {
			return ErrConflict
		}
		return nil
	}
	for _, q := range preview.Models {
		if q.Reference != in.Selection.Multimodal || q.Category != ModelCategoryMultimodal {
			continue
		}
		// Withdrawal makes a quoted draft stale. Do not reuse the old
		// confirmation even if the user has yet to reload the overview.
		quote, e := q.visionQuote()
		if e != nil || quote != in.VisionQuote {
			return ErrConflict
		}
		return nil
	}
	return ErrConflict
}
