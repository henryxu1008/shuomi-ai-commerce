package routeconfig

import (
	"context"
	"errors"
	"slices"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// A default is a preference, never a profile for an unspecified operation.
// Keep full-snapshot writes and unscoped ReadCategory on their original gates.
func (s *SharedModelService) textDefault(ctx context.Context, org string, ref ModelBindingReference) (ModelQualification, error) {
	return s.purposeBase(ctx, org, ModelCategoryText, ref, true, false)
}

func registeredText(ref ModelBindingReference) bool {
	return OwnedTextConnection(ref) != "" || PlatformConnection(ref.ID) != ""
}

// An existing dedicated plain chat remains an override even if it can no
// longer run. Inspect the saved identity only, without opening a credential.
func (s *SharedModelService) separateChat(ctx context.Context, org string, choice SharedModelSelection) (bool, error) {
	if _, ok := choice.ModelPurposes[string(ai.OperationAIWorkbenchChatPlan)]; ok {
		return true, nil
	}
	reg := s.RegisteredChat
	if reg == nil || reg.OrganizationID != org {
		return false, nil
	}
	if reg.Reader == nil {
		return false, ErrUnavailable
	}
	r, err := reg.Reader.Current(ctx, RegisteredPlainChatScope(org))
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	selected, err := readRegisteredChat(r, org)
	if err != nil {
		return false, err
	}
	return selected.Active != nil, nil
}

// Derive the action binding of this exact text registration without saving
// another selection. Only the action reader can produce its receipt and limits.
// The bool distinguishes this path from older, unrelated default categories.
func (s *SharedModelService) defaultConversation(ctx context.Context, org string, choice SharedModelSelection) (ModelQualification, bool, error) {
	var empty ModelQualification
	ref := choice.Text
	conn, version := OwnedTextRegistration(ref)
	if conn == "" && (PlatformConnection(ref.ID) == "" || ai.PlatformTextConnection(ref.ID) == "") {
		return empty, false, nil
	}
	purpose := string(ai.OperationCommerceGoalDecision)
	if !slices.Contains(s.EnabledPurposes(org), purpose) {
		return empty, false, nil
	}
	separate, err := s.separateChat(ctx, org, choice)
	if err != nil {
		return empty, true, err
	}
	if separate {
		// Keep the pre-existing platform selection path: it admits a
		// separately qualified static business profile, but never promotes
		// an unselected counted action. Owned registrations have no such
		// static route and must not replace the separate ordinary Chat.
		return empty, conn != "", nil
	}
	base, err := s.textDefault(ctx, org, ref)
	if err != nil || !base.Ready {
		return base, true, err
	}
	if conn == "" {
		if !platformCommerceBase(base) {
			return empty, false, nil
		}
		action, err := s.qualifyCommerceDecision(ctx, org, base)
		if err == nil && action.Ready && action.CommerceConfiguration == nil {
			// Operator-admitted profiles already have a separate route. They
			// are not counted-action receipts and must stay on that route.
			return empty, false, nil
		}
		return action, true, err
	}
	plan := base.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
	if base.Source != "enterprise" || base.CredentialOwner != "" || !plan.OwnedEnterpriseText() ||
		plan.ConnectionID != conn || plan.ClientName != ref.ID || plan.ModelID != base.Model || plan.BillingMode != ai.ModelUsageOnly {
		return empty, true, ErrNeedsConfiguration
	}
	snapshot := plan.OwnedTextSnapshot
	if snapshot == "" {
		snapshot = base.Model
	}
	actionRef := CommerceActionReference(org, conn, base.Model, version, plan.CredentialVersion, snapshot)
	if actionRef.ID == "" {
		return empty, true, ErrNeedsConfiguration
	}
	action, err := s.qualifyPurpose(ctx, org, purpose, actionRef)
	if err != nil {
		return empty, true, err
	}
	if action.Ready && (action.Model != base.Model || action.Channel != base.Channel || action.CommerceConfiguration == nil) {
		return empty, true, ErrNeedsConfiguration
	}
	if !action.Ready {
		action.ChannelName, action.Model, action.Channel = base.ChannelName, base.Model, base.Channel
	}
	return action, true, nil
}
