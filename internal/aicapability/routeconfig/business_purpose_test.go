package routeconfig

import (
	"context"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

type purposeCatalogFixture struct {
	sharedCatalogFixture
	evidence ai.TextCapacityEvidence
}

func (*purposeCatalogFixture) ModelOperations(string) []ai.Operation {
	return []ai.Operation{ai.OperationProductContentDecision, ai.OperationAIWorkbenchChatPlan, ai.OperationAIWorkbenchChatImages}
}
func (c *purposeCatalogFixture) QualifyModel(ctx context.Context, org string, cat ModelCategory, ref ModelBindingReference) (ModelQualification, error) {
	q, err := c.sharedCatalogFixture.QualifyModel(ctx, org, cat, ref)
	if q.Text == nil {
		return q, err
	}
	q.TextCapacities = map[string]ai.TextCapacityEvidence{string(ai.OperationProductContentDecision): c.evidence}
	q.TextProfiles = map[string]ai.ModelProfile{}
	for _, op := range c.ModelOperations(org) {
		q.TextProfiles[string(op)] = *q.Text
	}
	return q, err
}

func TestModelPurposeSelection(t *testing.T) {
	ctx := context.Background()
	repo := &sharedRepositoryFixture{}
	catalog := &purposeCatalogFixture{}
	s := &SharedModelService{Repository: repo, Catalog: catalog}
	authorize := func(context.Context) error { return nil }
	const org = "org-a"
	view, err := s.ModelPurposes(ctx, org, "")
	require.NoError(t, err)
	require.Len(t, view.Rows, 7)
	require.Nil(t, view.Rows[0].Current)
	require.False(t, view.Rows[0].Specified)
	ref := sharedChoiceFixture().Text
	chooseDefault := func(id, version string) {
		next := ModelBindingReference{ID: id, Version: ref.Version}
		q, e := s.qualify(ctx, org, ModelCategoryText, next)
		require.NoError(t, e)
		token, e := q.TextChoiceToken()
		require.NoError(t, e)
		_, err = s.ChooseText(ctx, org, "actor", "choose-"+id, TextChoiceInput{ExpectedRevision: version, Reference: next, Quote: token})
		require.NoError(t, err)
	}
	chooseDefault(ref.ID, NoRevision)
	view, err = s.ModelPurposes(ctx, org, ai.ContentCombined)
	require.NoError(t, err)
	require.Len(t, view.Options, 1)
	input := ModelPurposeInput{Purpose: ai.ContentCombined, Reference: &ref, Quote: view.Options[0].Quote, ExpectedRevision: view.Revision}
	wrong := input
	wrong.Purpose = ai.ContentTitle
	_, err = s.ChooseModelPurpose(ctx, org, "actor", "wrong", wrong, authorize)
	require.ErrorIs(t, err, ErrConflict)
	wrong = input
	wrong.ExpectedRevision = NoRevision
	_, err = s.ChooseModelPurpose(ctx, "org-b", "actor", "wrong-org", wrong, authorize)
	require.ErrorIs(t, err, ErrConflict)
	_, err = s.ChooseModelPurpose(ctx, org, "actor", "stale", wrong, authorize)
	require.ErrorIs(t, err, ErrConflict)
	_, err = s.ChooseModelPurpose(ctx, org, "actor", "denied", input, func(context.Context) error { return ErrUnavailable })
	require.ErrorIs(t, err, ErrUnavailable)
	rev, err := s.ChooseModelPurpose(ctx, org, "actor", "pin", input, authorize)
	require.NoError(t, err)
	require.Equal(t, ai.ContentCombined, rev.Payload.ModelPurposeCommand)
	_, err = s.Publish(ctx, org, "actor", "injected", SharedModelInput{ExpectedRevision: rev.ID, Selection: *rev.Payload.SharedModels})
	require.ErrorIs(t, err, ErrInvalid)
	current := func(p string) (string, string) {
		q, d, e := s.ReadModelPurpose(ctx, org, ai.OperationProductContentDecision, p)
		require.NoError(t, e)
		return q.Model, d
	}
	_, before := current(ai.ContentCombined)
	_, titleBefore := current(ai.ContentTitle)
	require.Equal(t, before, titleBefore)
	chooseDefault("next", rev.ID)
	title, _ := current(ai.ContentTitle)
	require.Equal(t, "next", title)
	combined, after := current(ai.ContentCombined)
	require.Equal(t, ref.ID, combined)
	require.Equal(t, before, after)
	_, _, err = s.ReadModelPurpose(ctx, org, ai.OperationAIWorkbenchChatPlan, ai.ContentCombined)
	require.ErrorIs(t, err, ErrInvalid)
	catalog.unready = ModelCategoryText
	_, _, err = s.ReadModelPurpose(ctx, org, ai.OperationProductContentDecision, ai.ContentCombined)
	require.ErrorIs(t, err, ErrNeedsConfiguration)
	view, err = s.ModelPurposes(ctx, org, ai.ContentCombined)
	require.NoError(t, err)
	require.Empty(t, view.Options)
	require.True(t, view.Rows[0].Specified)
	require.False(t, view.Rows[0].Current.Ready)
	_, err = s.ChooseModelPurpose(ctx, org, "actor", "clear", ModelPurposeInput{Purpose: ai.ContentCombined, Clear: true, ExpectedRevision: view.Revision}, authorize)
	require.NoError(t, err)
	catalog.unready = ""
	combined, _ = current(ai.ContentCombined)
	require.Equal(t, "next", combined)
}

type limitedCatalog struct{ purposeCatalogFixture }

func (*limitedCatalog) ModelOperations(string) []ai.Operation {
	return []ai.Operation{ai.OperationProductContentDecision, ai.OperationAIWorkbenchProjectPlan}
}
func (*limitedCatalog) PurposeAllowed(_ string, p string) bool {
	return p == ai.ContentTitle || p == string(ai.OperationAIWorkbenchProjectPlan)
}
func (*limitedCatalog) UsesOptionalProjectPlan(string) bool { return true }
func (*limitedCatalog) QualifyOptionalProjectPlan(context.Context, string, ModelBindingReference) (ModelQualification, error) {
	return ModelQualification{}, ErrNeedsConfiguration
}

func TestLimitedPurposeConfiguration(t *testing.T) {
	c := &limitedCatalog{}
	repo := &sharedRepositoryFixture{}
	s := &SharedModelService{Catalog: c, Repository: repo}
	ctx := t.Context()
	const org = "org"
	const planning = string(ai.OperationAIWorkbenchProjectPlan)
	view, err := s.ModelPurposes(ctx, org, ai.ContentTitle)
	require.NoError(t, err)
	opt := view.Options[0]
	input := ModelPurposeInput{ExpectedRevision: NoRevision, Purpose: ai.ContentCombined, Reference: &opt.Reference, Quote: opt.Quote}
	authorize := func(context.Context) error { return nil }
	_, err = s.ChooseModelPurpose(ctx, org, "actor", "hidden", input, authorize)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = s.ModelPurposes(ctx, org, ai.ContentCombined)
	require.ErrorIs(t, err, ErrNotFound)
	input.Purpose = ai.ContentTitle
	c.evidence = ai.TextCapacityEvidence{ValidUntil: 1}
	_, err = s.ChooseModelPurpose(ctx, org, "actor", "expired", input, authorize)
	require.ErrorIs(t, err, ErrNeedsConfiguration)
	c.evidence = ai.TextCapacityEvidence{}
	defaults, err := s.TextChoices(ctx, org)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{ai.ContentTitle, planning}, defaults.Purposes)
	_, err = s.ChooseText(ctx, org, "actor", "default", TextChoiceInput{ExpectedRevision: NoRevision, Reference: opt.Reference, Quote: defaults.Options[0].Quote})
	require.NoError(t, err)
	view, err = s.ModelPurposes(ctx, org, "")
	require.NoError(t, err)
	require.Len(t, view.Rows, 2)
	require.True(t, view.Rows[0].Current.Ready)
	require.False(t, view.Rows[1].Current.Ready)
	view, err = s.ModelPurposes(ctx, org, planning)
	require.NoError(t, err)
	require.Empty(t, view.Options)
	_, _, err = s.ReadProjectPlan(ctx, org)
	require.ErrorIs(t, err, ErrNeedsConfiguration)
}

func TestModelPurposeMultimodalSurvivesFullCategorySave(t *testing.T) {
	ctx := t.Context()
	repo := &sharedRepositoryFixture{}
	service := &SharedModelService{Repository: repo, Catalog: &purposeCatalogFixture{}}
	selection := sharedChoiceFixture()
	first, err := service.Publish(ctx, "org", "actor", "initial", SharedModelInput{ExpectedRevision: NoRevision, Selection: selection})
	require.NoError(t, err)
	const purpose = string(ai.OperationAIWorkbenchChatImages)
	view, err := service.ModelPurposes(ctx, "org", purpose)
	require.NoError(t, err)
	require.Len(t, view.Options, 1)
	require.Equal(t, ModelCategoryMultimodal, view.Options[0].Category)
	pinned, err := service.ChooseModelPurpose(ctx, "org", "actor", "pin", ModelPurposeInput{
		ExpectedRevision: first.ID, Purpose: purpose, Reference: &selection.Multimodal, Quote: view.Options[0].Quote,
	}, func(context.Context) error { return nil })
	require.NoError(t, err)
	require.Equal(t, selection.SchemaVersion, pinned.Payload.SharedModels.SchemaVersion)
	saved, err := service.Publish(ctx, "org", "actor", "whole", SharedModelInput{ExpectedRevision: pinned.ID, Selection: selection})
	require.NoError(t, err)
	require.Equal(t, selection.Multimodal, saved.Payload.SharedModels.ModelPurposes[purpose].Reference)
	require.Equal(t, selection.DefaultChannel, saved.Payload.SharedModels.DefaultChannel)
	q, _, err := service.ReadModelPurpose(ctx, "org", ai.OperationAIWorkbenchChatImages, "")
	require.NoError(t, err)
	require.Equal(t, ModelCategoryMultimodal, q.Category)
	defaults, err := service.TextChoices(ctx, "org")
	require.NoError(t, err)
	require.NotContains(t, defaults.Purposes, purpose)
}

type titleOnlyBindingFixture struct {
	sharedCatalogFixture
	withdrawn bool
	version   string
}

func (*titleOnlyBindingFixture) ModelOperations(string) []ai.Operation {
	return []ai.Operation{ai.OperationProductAgentDecision}
}
func (*titleOnlyBindingFixture) UsesTitleScope(org string) bool { return org == "org-a" }
func (*titleOnlyBindingFixture) ExplicitTitleOptions(string) []ModelOption {
	return []ModelOption{{Category: ModelCategoryText, Reference: ModelBindingReference{ID: "dedicated-title", Version: "v1"}}}
}
func (c *titleOnlyBindingFixture) QualifyTitle(ctx context.Context, org string, ref ModelBindingReference, explicit bool) (ModelQualification, error) {
	if ref != sharedChoiceFixture().Text && (!explicit || c.withdrawn || ref != c.ExplicitTitleOptions(org)[0].Reference) {
		return ModelQualification{}, ErrNeedsConfiguration
	}
	q, err := new(sharedCatalogFixture).QualifyModel(ctx, org, ModelCategoryText, ref)
	q.ProfileVersion += c.version
	q.TextProfiles = map[string]ai.ModelProfile{string(ai.OperationProductAgentDecision): *q.Text}
	return q, err
}
func TestExplicitTitleIndependentModel(t *testing.T) {
	const org = "org-a"
	p := string(ai.OperationProductAgentDecision)
	choice := sharedChoiceFixture()
	repo := &sharedRepositoryFixture{current: Revision{ID: "revision-1", SchemaVersion: 1, Scope: Scope{OrganizationID: org, Capability: SharedModelCapability}, Payload: Payload{SharedModels: &choice}}}
	cat := &titleOnlyBindingFixture{}
	s := &SharedModelService{Repository: repo, Catalog: cat}
	view, err := s.ModelPurposes(t.Context(), org, p)
	require.NoError(t, err)
	require.NotNil(t, view.Rows[0].Default)
	require.True(t, view.Rows[0].Default.Ready)
	require.Equal(t, view.Rows[0].Default, view.Rows[0].Current)
	require.Len(t, view.Options, 2)
	base, before, err := s.ReadModelPurpose(t.Context(), org, ai.OperationProductAgentDecision, "")
	require.NoError(t, err)
	require.Equal(t, choice.Text, base.Reference)
	var opt ModelOption
	for _, item := range view.Options {
		if item.Reference.ID == "dedicated-title" {
			opt = item
		}
	}
	require.NotEmpty(t, opt.Quote)
	cat.version = "-changed"
	_, err = s.ChooseModelPurpose(t.Context(), org, "actor", "stale-title", ModelPurposeInput{Purpose: p, Reference: &opt.Reference, Quote: opt.Quote, ExpectedRevision: view.Revision}, func(context.Context) error { return nil })
	require.ErrorIs(t, err, ErrConflict)
	cat.version = ""
	_, err = s.ChooseModelPurpose(t.Context(), org, "actor", "pick-title", ModelPurposeInput{Purpose: p, Reference: &opt.Reference, Quote: opt.Quote, ExpectedRevision: view.Revision}, func(context.Context) error { return nil })
	require.NoError(t, err)
	result, _, err := s.ReadModelPurpose(t.Context(), org, ai.OperationProductAgentDecision, "")
	require.NoError(t, err)
	require.True(t, result.Ready)
	require.Equal(t, opt.Reference, result.Reference)
	require.Equal(t, choice.Text, repo.current.Payload.SharedModels.Text)
	cat.withdrawn = true
	_, _, err = s.ReadModelPurpose(t.Context(), org, ai.OperationProductAgentDecision, "")
	require.ErrorIs(t, err, ErrNeedsConfiguration)
	view, err = s.ModelPurposes(t.Context(), org, p)
	require.NoError(t, err)
	require.True(t, view.Rows[0].Specified)
	require.False(t, view.Rows[0].Current.Ready)
	require.True(t, view.Rows[0].Default.Ready)
	_, err = s.ChooseModelPurpose(t.Context(), org, "actor", "reset-title", ModelPurposeInput{Purpose: p, Clear: true, ExpectedRevision: view.Revision}, func(context.Context) error { return nil })
	require.NoError(t, err)
	restored, after, err := s.ReadModelPurpose(t.Context(), org, ai.OperationProductAgentDecision, "")
	require.NoError(t, err)
	require.Equal(t, base, restored)
	require.Equal(t, before, after)
}
