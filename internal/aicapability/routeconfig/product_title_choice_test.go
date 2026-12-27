package routeconfig

import (
	"context"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

type pairedTitlesFixture struct {
	titleOnlyBindingFixture
	contentVersion                                  string
	noContent, mismatched, contentClosed, allClosed bool
}

func (c *pairedTitlesFixture) QualifyTitle(ctx context.Context, org string, ref ModelBindingReference, explicit bool) (ModelQualification, error) {
	if ref.ID != "initial" {
		return c.titleOnlyBindingFixture.QualifyTitle(ctx, org, ref, explicit)
	}
	q, e := c.sharedCatalogFixture.QualifyModel(ctx, org, ModelCategoryText, ref)
	q.TextProfiles = map[string]ai.ModelProfile{string(ai.OperationProductAgentDecision): *q.Text}
	return q, e
}

func (c *pairedTitlesFixture) ModelOperations(string) []ai.Operation {
	if c.allClosed {
		return nil
	}
	if c.contentClosed {
		return []ai.Operation{ai.OperationProductAgentDecision}
	}
	return []ai.Operation{ai.OperationProductAgentDecision, ai.OperationProductContentDecision}
}
func (c *pairedTitlesFixture) QualifyModel(ctx context.Context, org string, category ModelCategory, ref ModelBindingReference) (ModelQualification, error) {
	q, e := c.sharedCatalogFixture.QualifyModel(ctx, org, category, ref)
	q.ProfileVersion += c.contentVersion
	if !c.noContent {
		p := *q.Text
		if c.mismatched {
			p.CredentialVersion = "other"
		}
		q.TextProfiles = map[string]ai.ModelProfile{string(ai.OperationProductContentDecision): p}
	}
	return q, e
}

func TestProductTitleOneChoiceKeepsExecutionPurposes(t *testing.T) {
	const org = "org-a"
	const unified = "product.title"
	const optimize = string(ai.OperationProductAgentDecision)
	ctx := t.Context()
	initial := sharedChoiceFixture()
	initial.Text.ID = "initial"
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	repo := &sharedRepositoryFixture{current: Revision{ID: "rev1", Scope: scope, SchemaVersion: 1, Payload: Payload{SharedModels: &initial}}}
	cat := &pairedTitlesFixture{}
	s := &SharedModelService{Catalog: cat, Repository: repo}
	allow := func(context.Context) error { return nil }
	read := func(p, expected string) {
		t.Helper()
		q, _, err := s.ReadModelPurpose(ctx, org, ai.PurposeOperation(p), p)
		require.NoError(t, err)
		require.Equal(t, expected, q.Reference.ID)
		if p == ai.ContentTitle {
			ref, err := ReadEnterprisePurposeChoice(ctx, repo, cat, org, p)
			require.NoError(t, err)
			require.Equal(t, q.Reference, ref)
		}
	}
	view := func() ModelPurposeView {
		t.Helper()
		v, err := s.ModelPurposes(ctx, org, unified)
		require.NoError(t, err)
		require.Len(t, v.Rows, 1)
		return v
	}
	checkList := func(follow bool) {
		t.Helper()
		all, e := s.ModelPurposes(ctx, org, "")
		require.NoError(t, e)
		var names []string
		for _, row := range all.Rows {
			names = append(names, row.Purpose)
		}
		require.Contains(t, names, unified)
		require.NotContains(t, names, optimize)
		require.NotContains(t, names, ai.ContentTitle)
		text, e := s.TextChoices(ctx, org)
		require.NoError(t, e)
		require.NotContains(t, text.Purposes, optimize)
		require.NotContains(t, text.Purposes, ai.ContentTitle)
		if follow {
			require.Contains(t, text.Purposes, unified)
		} else {
			require.NotContains(t, text.Purposes, unified)
		}
	}
	checkList(true)
	v := view()
	require.Len(t, v.Options, 1)
	require.Equal(t, initial.Text, v.Rows[0].Current.Reference)
	require.Equal(t, ai.Operation(""), ai.PurposeOperation(unified))
	opt := v.Options[0]
	input := ModelPurposeInput{Purpose: unified, ExpectedRevision: v.Revision, Reference: &opt.Reference, Quote: opt.Quote}
	choose := func(in ModelPurposeInput) error {
		_, e := s.ChooseModelPurpose(ctx, org, "actor", "change", in, allow)
		return e
	}
	for _, p := range []string{optimize, ai.ContentTitle} {
		split := input
		split.Purpose = p
		require.ErrorIs(t, choose(split), ErrNotFound)
		_, e := s.ModelPurposes(ctx, org, p)
		require.ErrorIs(t, e, ErrNotFound)
		read(p, "initial")
	}
	cat.contentVersion = "-new"
	require.ErrorIs(t, choose(input), ErrConflict)
	cat.contentVersion = ""
	cat.version = "-new"
	require.ErrorIs(t, choose(input), ErrConflict)
	cat.version = ""
	cat.noContent = true
	require.Empty(t, view().Options)
	require.ErrorIs(t, choose(input), ErrNeedsConfiguration)
	cat.noContent = false
	cat.mismatched = true
	require.Empty(t, view().Options)
	cat.mismatched = false
	_, e := s.ChooseModelPurpose(ctx, org, "actor", "denied", input, func(context.Context) error { return ErrUnavailable })
	require.ErrorIs(t, e, ErrUnavailable)
	require.Zero(t, repo.commits)
	require.NoError(t, choose(input))
	require.Len(t, repo.current.Payload.SharedModels.ModelPurposes, 1)
	require.Equal(t, unified, repo.current.Payload.ModelPurposeCommand)
	require.ErrorIs(t, choose(input), ErrConflict)
	checkList(false)
	read(optimize, opt.Model)
	read(ai.ContentTitle, opt.Model)
	read(ai.ContentCombined, "initial")
	cat.noContent = true
	_, _, err := s.ReadModelPurpose(ctx, org, ai.OperationProductContentDecision, ai.ContentTitle)
	require.ErrorIs(t, err, ErrNeedsConfiguration)
	read(optimize, opt.Model)
	require.False(t, view().Rows[0].Current.Ready)
	cat.noContent = false
	cat.contentClosed = true
	_, _, err = s.ReadModelPurpose(ctx, org, ai.OperationProductContentDecision, ai.ContentTitle)
	require.ErrorIs(t, err, ErrNeedsConfiguration)
	read(optimize, opt.Model)
	_, err = ReadEnterprisePurposeChoice(ctx, repo, cat, org, ai.ContentTitle)
	require.ErrorIs(t, err, ErrNeedsConfiguration)
	require.Empty(t, view().Options)
	input.ExpectedRevision = repo.current.ID
	require.Error(t, choose(input))
	old := input
	old.Purpose = optimize
	require.Error(t, choose(old))
	cat.allClosed = true
	require.True(t, s.HasModelPurposeSettings(org, repo.current.Payload.SharedModels))
	require.Empty(t, view().Options)
	require.NoError(t, choose(ModelPurposeInput{ExpectedRevision: repo.current.ID, Purpose: unified, Clear: true}))
	require.False(t, s.HasModelPurposeSettings(org, repo.current.Payload.SharedModels))
	cat.allClosed = false
	read(optimize, "initial")
	cat.contentClosed = false
	read(ai.ContentTitle, "initial")
	checkList(true)
}

func TestContentInheritanceResolvesOnceForSettingsExecutionAndSpecialGrants(t *testing.T) {
	const org = "org-a"
	ctx := t.Context()
	initial := sharedChoiceFixture()
	group := PurposeSelection{Reference: initial.Text, Model: initial.Text.ID}
	initial.Text.ID = "initial"
	exception := PurposeSelection{Reference: ModelBindingReference{ID: "dedicated-title", Version: "v1"}, Model: "dedicated-title"}
	initial.ModelPurposes = map[string]PurposeSelection{
		ContentAgentDefault: group, ai.ContentDescription: exception,
	}
	repo := &sharedRepositoryFixture{current: Revision{ID: "rev1", Scope: Scope{OrganizationID: org, Capability: SharedModelCapability}, SchemaVersion: 1, Payload: Payload{SharedModels: &initial}}}
	cat := &pairedTitlesFixture{}
	s := SharedModelService{Catalog: cat, Repository: repo}
	read := func(p string, want ModelBindingReference) {
		t.Helper()
		q, _, err := s.ReadModelPurpose(ctx, org, ai.PurposeOperation(p), p)
		require.NoError(t, err, p)
		require.Equal(t, want, q.Reference, p)
		if p != titleOptimization {
			ref, err := ReadEnterprisePurposeChoice(ctx, repo, cat, org, p)
			require.NoError(t, err)
			require.Equal(t, want, ref)
		}
	}
	row := func(p string) ModelPurposeRow {
		t.Helper()
		view, err := s.ModelPurposes(ctx, org, p)
		require.NoError(t, err)
		require.Len(t, view.Rows, 1)
		return view.Rows[0]
	}
	clear := func(p string) {
		t.Helper()
		_, err := s.ChooseModelPurpose(ctx, org, "admin", "clear-"+p, ModelPurposeInput{ExpectedRevision: repo.current.ID, Purpose: p, Clear: true}, func(context.Context) error { return nil })
		require.NoError(t, err)
	}
	for _, p := range []string{titleOptimization, ai.ContentTitle, ai.ContentSellingPoints, ai.ContentSEO, ai.ContentCombined} {
		read(p, group.Reference)
	}
	read(ai.ContentDescription, exception.Reference)
	for _, p := range []string{ProductTitlePurpose, ai.ContentDescription, ai.ContentSellingPoints, ai.ContentSEO} {
		r := row(p)
		require.True(t, r.DefaultFromAgent)
		require.Equal(t, group.Reference, r.Default.Reference)
		require.True(t, r.Default.Ready)
		require.Equal(t, p == ai.ContentDescription, r.Specified)
		if !r.Specified {
			require.Equal(t, r.Default, r.Current)
		}
	}
	require.False(t, row(ContentAgentDefault).DefaultFromAgent)
	require.Equal(t, initial.Text, row(ContentAgentDefault).Default.Reference)
	affected, err := s.TextChoices(ctx, org)
	require.NoError(t, err)
	require.Empty(t, affected.Purposes)
	require.Zero(t, repo.commits)
	// A split pin overrides only its own operation until both are unified.
	initial.ModelPurposes[ai.ContentTitle] = initial.ModelPurposes[ContentAgentDefault]
	require.NotNil(t, row(ProductTitlePurpose).SeparateTitleSettings)
	delete(initial.ModelPurposes, ContentAgentDefault)
	affected, err = s.TextChoices(ctx, org)
	require.NoError(t, err)
	require.Contains(t, affected.Purposes, titleOptimization)
	require.NotContains(t, affected.Purposes, ai.ContentTitle)
	require.NotContains(t, affected.Purposes, ProductTitlePurpose)
	split := row(ProductTitlePurpose).SeparateTitleSettings
	require.NotNil(t, split)
	require.True(t, split.Generation.Specified)
	require.Equal(t, group.Reference, split.Generation.Current.Reference)
	require.False(t, split.Optimization.Specified)
	require.Equal(t, initial.Text, split.Optimization.Current.Reference)
	initial.ModelPurposes[titleOptimization] = group
	delete(initial.ModelPurposes, ai.ContentTitle)
	affected, err = s.TextChoices(ctx, org)
	require.NoError(t, err)
	require.Contains(t, affected.Purposes, ai.ContentTitle)
	require.NotContains(t, affected.Purposes, titleOptimization)
	delete(initial.ModelPurposes, titleOptimization)
	initial.ModelPurposes[ai.ContentTitle] = group
	initial.ModelPurposes[ContentAgentDefault] = PurposeSelection{Reference: initial.Text, Model: initial.Text.ID}
	read(ai.ContentTitle, group.Reference)
	read(titleOptimization, initial.Text)
	delete(initial.ModelPurposes, ai.ContentTitle)
	initial.ModelPurposes[ContentAgentDefault] = group
	initial.ModelPurposes[ProductTitlePurpose] = exception
	read(ai.ContentTitle, exception.Reference)
	read(titleOptimization, exception.Reference)
	read(ai.ContentCombined, group.Reference)
	cat.contentClosed = true
	read(titleOptimization, exception.Reference)
	_, _, err = s.ReadModelPurpose(ctx, org, ai.OperationProductContentDecision, ai.ContentTitle)
	require.ErrorIs(t, err, ErrNeedsConfiguration)
	cat.contentClosed = false
	clear(ProductTitlePurpose)
	cat.contentClosed = true
	_, _, err = s.ReadModelPurpose(ctx, org, ai.OperationProductAgentDecision, "")
	require.ErrorIs(t, err, ErrNeedsConfiguration)
	cat.contentClosed = false
	read(titleOptimization, group.Reference)
	read(ai.ContentTitle, group.Reference)
	clear(ai.ContentDescription)
	read(ai.ContentDescription, group.Reference)
	clear(ContentAgentDefault)
	require.False(t, row(ProductTitlePurpose).DefaultFromAgent)
	read(ai.ContentTitle, initial.Text)
	read(titleOptimization, initial.Text)
	read(ai.ContentDescription, initial.Text)
}

func TestExistingTitleSelectionsStayIndependentUntilExplicitChange(t *testing.T) {
	const org = "org-a"
	const opt = string(ai.OperationProductAgentDecision)
	old := sharedChoiceFixture()
	old.ModelPurposes = map[string]PurposeSelection{
		opt:                {Reference: ModelBindingReference{ID: "dedicated-title", Version: "v1"}, Model: "dedicated-title"},
		ai.ContentTitle:    {Reference: ModelBindingReference{ID: "another", Version: "v2"}, Model: "another"},
		ai.ContentCombined: {Reference: old.Text, Model: old.Text.ID},
	}
	repo := &sharedRepositoryFixture{current: Revision{ID: "prior", Scope: Scope{OrganizationID: org, Capability: SharedModelCapability}, SchemaVersion: 1, Payload: Payload{SharedModels: &old}}}
	s := SharedModelService{Catalog: &pairedTitlesFixture{}, Repository: repo}
	ctx := t.Context()
	for _, p := range []string{opt, ai.ContentTitle} {
		q, _, e := s.ReadModelPurpose(ctx, org, ai.PurposeOperation(p), p)
		require.NoError(t, e)
		require.Equal(t, old.ModelPurposes[p].Reference, q.Reference)
	}
	v, e := s.ModelPurposes(ctx, org, "product.title")
	require.NoError(t, e)
	require.True(t, v.Rows[0].Specified)
	require.Nil(t, v.Rows[0].Current)
	require.NotNil(t, v.Rows[0].SeparateTitleSettings)
	require.True(t, v.Rows[0].SeparateTitleSettings.Generation.Specified)
	require.True(t, v.Rows[0].SeparateTitleSettings.Optimization.Specified)
	require.Equal(t, old.Text, v.Rows[0].Default.Reference)
	conflict := sharedChoiceFixture()
	conflict.ModelPurposes = map[string]PurposeSelection{ProductTitlePurpose: old.ModelPurposes[opt], ai.ContentTitle: old.ModelPurposes[ai.ContentTitle]}
	require.ErrorIs(t, conflict.Validate(), ErrInvalid)
	require.Zero(t, repo.commits)
	_, e = s.ChooseModelPurpose(ctx, org, "actor", "restore", ModelPurposeInput{Purpose: "product.title", ExpectedRevision: v.Revision, Clear: true}, func(context.Context) error { return nil })
	require.NoError(t, e)
	require.Len(t, old.ModelPurposes, 3)
	require.Len(t, repo.current.Payload.SharedModels.ModelPurposes, 1)
	require.Contains(t, repo.current.Payload.SharedModels.ModelPurposes, ai.ContentCombined)
}
