package routeconfig

import (
	"context"
	"errors"
	"slices"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// ReadWorkbenchPlanning keeps the planning protocol but selects the credential,
// model and route revision of its consumer. The source is supplied by the
// workbench, never by the model or the settings API.
func (s *SharedModelService) ReadWorkbenchPlanning(ctx context.Context, org, source string) (ModelQualification, string, error) {
	if s == nil || s.Repository == nil || s.Catalog == nil || !ValidFact(org, 128) {
		return ModelQualification{}, "", ErrUnavailable
	}
	op := ai.PurposeOperation(source)
	enabled := s.EnabledPurposes(org)
	if len(enabled) == 0 {
		// Legacy full-category deployments have no per-purpose menu. Both
		// profiles must still be in the original approved category.
		catalog, ok := s.Catalog.(interface{ FullCategoryOnly() bool })
		if !ok || !catalog.FullCategoryOnly() {
			return ModelQualification{}, "", ErrNeedsConfiguration
		}
		original, _, err := readSharedSnapshot(ctx, s.Repository, Scope{OrganizationID: org, Capability: SharedModelCapability})
		if err != nil {
			return ModelQualification{}, "", err
		}
		if original.Text.ID == "" || len(original.ModelPurposes) != 0 {
			return ModelQualification{}, "", ErrNeedsConfiguration
		}
		q, err := s.qualify(ctx, org, ModelCategoryText, original.Text)
		if err != nil {
			return q, "", err
		}
		rev, err := q.routeRevision(original, ModelCategoryText)
		if err != nil {
			return q, "", err
		}
		if op == ai.OperationCommerceGoalDecision {
			if _, e := s.RegisteredChat.Resolve(ctx, org); !errors.Is(e, ErrNotFound) {
				return ModelQualification{}, "", ErrNeedsConfiguration
			}
		} else if _, ok := q.TextProfiles[string(op)]; !ok || (op != ai.OperationProductAgentDecision && op != ai.OperationProductContentDecision) {
			return ModelQualification{}, "", ErrNeedsConfiguration
		}
		return s.checkPlanner(ctx, org, q, rev)
	}
	if !slices.Contains(enabled, string(ai.OperationAIWorkbenchChatPlan)) {
		return ModelQualification{}, "", ErrNeedsConfiguration
	}
	if op == ai.OperationCommerceGoalDecision {
		return s.workbenchSkill(ctx, org, enabled)
	}
	if op != ai.OperationProductAgentDecision && op != ai.OperationProductContentDecision {
		return ModelQualification{}, "", ErrInvalid
	}
	if !slices.Contains(enabled, source) {
		return ModelQualification{}, "", ErrNeedsConfiguration
	}
	q, rev, err := s.ReadModelPurpose(ctx, org, op, source)
	if err != nil {
		return q, "", err
	}
	// The dedicated title projection only contains its execution profile.
	// Requalify that exact reference, never a second lookup of the default.
	if op == ai.OperationProductAgentDecision {
		bound := q.TextProfiles[source]
		q, err = s.textDefault(ctx, org, q.Reference)
		if err != nil {
			return q, "", err
		}
		content := q.TextProfiles[string(ai.OperationProductContentDecision)]
		if bound.ModelID == "" || bound.ModelID != content.ModelID || bound.ClientName != content.ClientName || bound.ConnectionID != content.ConnectionID || bound.CredentialVersion != content.CredentialVersion || bound.EndpointIdentityDigest != content.EndpointIdentityDigest || bound.BillingMode != content.BillingMode || bound.OfficialTariff != content.OfficialTariff {
			return ModelQualification{}, "", ErrNeedsConfiguration
		}
	}
	return s.checkPlanner(ctx, org, q, rev)
}

func (s *SharedModelService) checkPlanner(ctx context.Context, org string, q ModelQualification, rev string) (ModelQualification, string, error) {
	q, err := s.forPurpose(ctx, org, ai.OperationAIWorkbenchChatPlan, q)
	if err != nil {
		return q, "", err
	}
	if !q.Ready || rev == "" || q.CommerceConfiguration != nil {
		return ModelQualification{}, "", ErrNeedsConfiguration
	}
	return q, rev, nil
}

// An active reply-only registration cannot run a skill. Never fall back to
// another credential when the chosen conversation or its proof is stale.
func (s *SharedModelService) workbenchSkill(ctx context.Context, org string, enabled []string) (ModelQualification, string, error) {
	choice, _, err := readSharedSnapshot(ctx, s.Repository, Scope{OrganizationID: org, Capability: SharedModelCapability})
	if err != nil {
		return ModelQualification{}, "", err
	}
	const commerce = string(ai.OperationCommerceGoalDecision)
	if item, ok := choice.ModelPurposes[commerce]; ok {
		if !slices.Contains(enabled, commerce) {
			return ModelQualification{}, "", ErrNeedsConfiguration
		}
		action, err := s.qualifyPurpose(ctx, org, commerce, item.Reference)
		if err != nil {
			return ModelQualification{}, "", err
		}
		quote, err := purposeQuote(action, commerce)
		if err != nil {
			return ModelQualification{}, "", err
		}
		ref := item.Reference
		if CommerceActionConnection(ref) != "" {
			lookup, ok := s.Catalog.(interface {
				CommerceTextReference(context.Context, string, CommerceActionConfiguration) (ModelBindingReference, error)
			})
			if !ok || action.CommerceConfiguration == nil {
				return ModelQualification{}, "", ErrNeedsConfiguration
			}
			ref, err = lookup.CommerceTextReference(ctx, org, *action.CommerceConfiguration)
			if err != nil {
				return ModelQualification{}, "", err
			}
		}
		base, err := s.textDefault(ctx, org, ref)
		if err != nil {
			return base, "", err
		}
		if !base.Ready || base.Model != action.Model || base.Channel != action.Channel || base.CredentialOwner != action.CredentialOwner {
			return ModelQualification{}, "", ErrNeedsConfiguration
		}
		if evidence := action.CommerceConfiguration; evidence != nil {
			plan := base.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
			if plan.ConnectionID != evidence.ConnectionID || plan.CredentialVersion != evidence.CredentialReference || plan.ModelID != evidence.Model {
				return ModelQualification{}, "", ErrNeedsConfiguration
			}
			if conn, version := OwnedTextRegistration(ref); conn != "" {
				snapshot := plan.OwnedTextSnapshot
				if snapshot == "" {
					snapshot = plan.ModelID
				}
				if !plan.OwnedEnterpriseText() || CommerceActionReference(org, conn, plan.ModelID, version, plan.CredentialVersion, snapshot) != item.Reference {
					return ModelQualification{}, "", ErrNeedsConfiguration
				}
			}
		}
		rev, err := sharedDigest(struct {
			Chat, Profile string
			Binding       ModelBindingReference
		}{quote, base.ProfileVersion, ref})
		if err != nil {
			return ModelQualification{}, "", err
		}
		return s.checkPlanner(ctx, org, base, rev)
	}
	if _, err := s.RegisteredChat.Resolve(ctx, org); !errors.Is(err, ErrNotFound) {
		if err != nil {
			return ModelQualification{}, "", err
		}
		return ModelQualification{}, "", ErrNeedsConfiguration
	}
	// Without a separate conversation, both ordinary Chat and inherited
	// commerce use the text choice. Work from this one saved revision.
	effective := choice.effective(string(ai.OperationAIWorkbenchChatPlan), ModelCategoryText)
	if effective.Text.ID == "" {
		return ModelQualification{}, "", ErrNeedsConfiguration
	}
	q, err := s.textDefault(ctx, org, effective.Text)
	if err != nil {
		return q, "", err
	}
	rev, err := q.routeRevision(effective, ModelCategoryText)
	if err != nil {
		return ModelQualification{}, "", err
	}
	return s.checkPlanner(ctx, org, q, rev)
}
