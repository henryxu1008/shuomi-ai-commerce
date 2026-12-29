package routeconfig

import (
	"context"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

type unifiedPlanningCatalog struct{ purposeCatalogFixture }

func (c *unifiedPlanningCatalog) ModelOperations(org string) []ai.Operation {
	return append(c.purposeCatalogFixture.ModelOperations(org), ai.OperationCommerceGoalDecision)
}

func TestUnifiedChatPlanningNoNewOverride(t *testing.T) {
	ctx := t.Context()
	const org = "org-a"
	const plan = string(ai.OperationAIWorkbenchChatPlan)
	r := new(sharedRepositoryFixture)
	s := SharedModelService{Repository: r, Catalog: &unifiedPlanningCatalog{}}
	v, err := s.TextChoices(ctx, org)
	require.NoError(t, err)
	require.NotContains(t, v.Purposes, plan)
	ref := sharedChoiceFixture().Text
	q, err := s.qualifyPurpose(ctx, org, plan, ref)
	require.NoError(t, err)
	quote, err := purposeQuote(q, plan)
	require.NoError(t, err)
	allow := func(context.Context) error { return nil }
	_, err = s.ChooseModelPurpose(ctx, org, "actor", "obsolete", ModelPurposeInput{Purpose: plan, Reference: &ref, Quote: quote, ExpectedRevision: NoRevision}, allow)
	require.ErrorIs(t, err, ErrNotFound)
	require.Zero(t, r.commits)
	old := sharedChoiceFixture()
	old.ModelPurposes = map[string]PurposeSelection{plan: {Reference: ref, ChannelName: "OpenAI", Model: ref.ID}}
	r.current = Revision{ID: "old", SchemaVersion: 1, Scope: Scope{OrganizationID: org, Capability: SharedModelCapability}, Payload: Payload{SharedModels: &old}}
	v2, err := s.ModelPurposes(ctx, org, plan)
	require.NoError(t, err)
	require.Empty(t, v2.Options)
	require.True(t, v2.Rows[0].Specified)
	saved, err := s.ChooseModelPurpose(ctx, org, "actor", "release", ModelPurposeInput{Purpose: plan, Clear: true, ExpectedRevision: "old"}, allow)
	require.NoError(t, err)
	require.Empty(t, saved.Payload.SharedModels.ModelPurposes)
	require.Equal(t, old.Text, saved.Payload.SharedModels.Text)
}

func TestPlanningIsBoundToExecutionEvenWhenChatDiffers(t *testing.T) {
	ctx := t.Context()
	const org = "org-a"
	choice := sharedChoiceFixture()
	ref := func(id string) PurposeSelection {
		return PurposeSelection{Reference: ModelBindingReference{ID: id, Version: "binding-v1"}, Model: id}
	}
	choice.ModelPurposes = map[string]PurposeSelection{
		string(ai.OperationAIWorkbenchChatPlan): ref("legacy-plan"),
		ContentAgentDefault:                     ref("content"),
		ai.ContentSEO:                           ref("search"),
	}
	r := &sharedRepositoryFixture{current: Revision{SchemaVersion: 1, ID: "saved", Scope: Scope{OrganizationID: org, Capability: SharedModelCapability}, Payload: Payload{SharedModels: &choice}}}
	s := SharedModelService{Repository: r, Catalog: &unifiedPlanningCatalog{}}
	for purpose, model := range map[string]string{ai.ContentSEO: "search", ai.ContentCombined: "content", ai.ContentDescription: "content"} {
		q, rev, err := s.ReadWorkbenchPlanning(ctx, org, purpose)
		require.NoError(t, err)
		require.Equal(t, model, q.Model)
		_, expected, err := s.ReadModelPurpose(ctx, org, ai.OperationProductContentDecision, purpose)
		require.NoError(t, err)
		require.Equal(t, expected, rev)
	}
	_, _, err := s.ReadWorkbenchPlanning(ctx, org, string(ai.OperationProductSelectionDecision))
	require.Error(t, err)
	_, _, err = s.ReadWorkbenchPlanning(ctx, "other", ai.ContentSEO)
	require.Error(t, err)
	q, _, err := s.ReadWorkbenchPlanning(ctx, org, string(ai.OperationCommerceGoalDecision))
	require.NoError(t, err)
	require.Equal(t, "legacy-plan", q.Model)
	choice.ModelPurposes[string(ai.OperationCommerceGoalDecision)] = ref("broken")
	_, _, err = s.ReadWorkbenchPlanning(ctx, org, string(ai.OperationCommerceGoalDecision))
	require.Error(t, err, "no fallback to independent Chat when explicitly configured")
}
