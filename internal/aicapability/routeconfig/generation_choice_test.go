package routeconfig

import (
	"context"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
	"testing"
)

func presetGenerationFixture(org string) AbilityImageOption {
	conn := ai.ScopedCommandID("uc-", "fixture", org, "actor", "one")
	m := cred.Metadata{OrganizationID: org, ConnectionID: conn, Provider: "volcengine", Region: "cn-beijing", Account: "fixture", Revision: 1, Enabled: true, KeyPresent: true, Channel: "ark-beijing-chat-v1", BaseURL: "https://ark.cn-beijing.volces.com/api/v3"}.WithIdentity()
	p := ImageProfile{Provider: m.Provider, ConnectionID: conn, Model: "ark-test", Protocol: PresetImageProtocol, EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference, ConfigurationVersion: ai.ScopedCommandID("media-", "fixture", org, "generation", conn)}
	p.Billing = ai.OfficialModelBilling{ImageVariant: "ark-single-v1", UsageBound: ai.BillableModelUsage{MappingVersion: ai.PresetImageItemsV1, Complete: true, OutputImageItems: 1}, OfficialTariff: ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, Model: p.Model, Channel: m.Channel, Currency: "CNY", PriceVersion: p.ConfigurationVersion, UsageVersion: ai.PresetImageItemsV1, Rates: ai.OfficialModelRates{OutputImagePerItem: 130000}}}
	return AbilityImageOption{BindingID: AbilityImageBinding("generation", org, conn, p.Model), RevisionID: p.ConfigurationVersion, CredentialOwner: org, Profile: p, Credential: m, BaseURL: m.BaseURL, Ability: "generation"}
}

func TestGenerationChoicePresetBinding(t *testing.T) {
	org := "org-1"
	o := presetGenerationFixture(org)
	opt, err := generationOption(org, o)
	require.NoError(t, err)
	require.Equal(t, "enterprise", opt.Source)
	o.BaseURL = "https://example.invalid"
	_, err = generationOption(org, o)
	require.Error(t, err)
}

func TestGenerationChoiceNeverInheritsEditsOrStaleChoices(t *testing.T) {
	require.True(t, ValidModelChoicePurpose("pod.artwork.generate"))
	require.True(t, ValidModelChoicePurpose("image.generation.default"))
	own := ModelOption{Reference: ModelBindingReference{ID: "gen", Version: "v1"}, Model: "image", Source: "enterprise", Ready: true}
	platform := ModelOption{Reference: ModelBindingReference{ID: "other", Version: "v2"}, Model: "second", Source: "platform", Ready: true}
	later := own
	later.Reference.Version = "v3"
	choice := SharedModelSelection{Image: platform.Reference, ModelPurposes: map[string]PurposeSelection{ManualProductImagePurpose: {Reference: platform.Reference, Model: platform.Model}}}
	row := generationChoice(choice, []ModelOption{platform, own})
	require.False(t, row.Specified)
	require.Equal(t, own.Reference, row.Current.Reference)
	require.Nil(t, generationChoice(choice, []ModelOption{platform}).Current)
	require.Nil(t, generationChoice(choice, []ModelOption{own, later}).Current)
	choice.ModelPurposes[GenerationDefault] = PurposeSelection{Reference: platform.Reference, Model: platform.Model}
	require.Equal(t, platform.Reference, generationChoice(choice, []ModelOption{own, platform}).Current.Reference)
	require.False(t, generationChoice(choice, []ModelOption{own}).Current.Ready)
	choice.ModelPurposes[ArtworkPurpose] = PurposeSelection{Reference: own.Reference, Model: own.Model}
	row = generationChoice(choice, []ModelOption{platform, own})
	require.True(t, row.ArtworkNeedsConfirmation)
	require.Equal(t, platform.Reference, row.Current.Reference)
}

type generationCatalogFixture struct {
	purposeCatalogFixture
	locked AbilityImageOption
}

func (*generationCatalogFixture) GenerationImages(context.Context, string, bool) ([]AbilityImageOption, error) {
	return nil, nil
}
func (c *generationCatalogFixture) LockGenerationImage(context.Context, CredentialReader, string, ModelBindingReference) (AbilityImageOption, error) {
	return c.locked, nil
}

func TestGenerationSettingsRetireOnlyTheArtworkOverride(t *testing.T) {
	ctx := t.Context()
	const org = "org-a"
	choice := sharedChoiceFixture()
	pin := PurposeSelection{Reference: ModelBindingReference{ID: "original", Version: "v1"}, Model: "original"}
	choice.ModelPurposes = map[string]PurposeSelection{ArtworkPurpose: pin, ManualProductImagePurpose: pin}
	repo := &sharedRepositoryFixture{current: Revision{ID: "prior", Scope: Scope{OrganizationID: org, Capability: SharedModelCapability}, SchemaVersion: 1, Payload: Payload{SharedModels: &choice}}}
	s := SharedModelService{Repository: repo, Catalog: &generationCatalogFixture{}, ArtworkOrganization: org}
	v, e := s.ModelPurposes(ctx, org, "")
	require.NoError(t, e)
	for _, row := range v.Rows {
		require.NotEqual(t, ArtworkPurpose, row.Purpose)
	}
	_, e = s.ModelPurposes(ctx, org, ArtworkPurpose)
	require.ErrorIs(t, e, ErrNotFound)
	text, e := s.TextChoices(ctx, org)
	require.NoError(t, e)
	for _, p := range []string{GenerationDefault, ArtworkPurpose, ManualProductImagePurpose} {
		require.NotContains(t, text.Purposes, p)
	}
	input := ModelPurposeInput{Purpose: ArtworkPurpose, ExpectedRevision: v.Revision, Clear: true}
	apply := func(key string) error {
		_, err := s.ChooseModelPurpose(ctx, org, "actor", key, input, func(context.Context) error { return nil })
		return err
	}
	require.ErrorIs(t, apply("direct"), ErrNotFound)
	input.Purpose = GenerationDefault
	require.ErrorIs(t, apply("old-page"), ErrConflict)
	input.ConfirmArtwork = true
	input.ExpectedRevision = "stale"
	require.ErrorIs(t, apply("stale"), ErrConflict)
	input.ExpectedRevision = v.Revision
	require.NoError(t, apply("clear"))
	require.NotContains(t, repo.current.Payload.SharedModels.ModelPurposes, ArtworkPurpose)
	require.Equal(t, pin, repo.current.Payload.SharedModels.ModelPurposes[ManualProductImagePurpose])
	require.Contains(t, choice.ModelPurposes, ArtworkPurpose)
}

type generationRepositoryFixture struct {
	sharedRepositoryFixture
	CredentialReader
}

func (r *generationRepositoryFixture) Publish(ctx context.Context, cmd Command, build func(CredentialReader, string) (Payload, error)) (Revision, error) {
	return r.sharedRepositoryFixture.Publish(ctx, cmd, func(_ CredentialReader, version string) (Payload, error) {
		return build(r, version)
	})
}

func TestGenerationConfirmReplacesArtworkAndPinsQuotedModelTogether(t *testing.T) {
	const org = "org-a"
	choice := sharedChoiceFixture()
	choice.ModelPurposes = map[string]PurposeSelection{ArtworkPurpose: {Reference: ModelBindingReference{ID: "original", Version: "v1"}, Model: "original"}}
	repo := &generationRepositoryFixture{}
	repo.current = Revision{ID: "prior", Scope: Scope{OrganizationID: org, Capability: SharedModelCapability}, SchemaVersion: 1, Payload: Payload{SharedModels: &choice}}
	catalog := &generationCatalogFixture{locked: presetGenerationFixture(org)}
	service := SharedModelService{Repository: repo, Catalog: catalog, ArtworkOrganization: org}
	opt, err := generationOption(org, catalog.locked)
	require.NoError(t, err)
	input := ModelPurposeInput{ExpectedRevision: "prior", Purpose: GenerationDefault, Reference: &opt.Reference, ConfirmArtwork: true, Quote: "outdated"}
	authorize := func(context.Context) error { return nil }
	_, err = service.ChooseModelPurpose(t.Context(), org, "actor", "changed", input, authorize)
	require.ErrorIs(t, err, ErrConflict)
	require.Contains(t, repo.current.Payload.SharedModels.ModelPurposes, ArtworkPurpose)
	input.Quote = opt.Quote
	_, err = service.ChooseModelPurpose(t.Context(), org, "actor", "confirmed", input, authorize)
	require.NoError(t, err)
	saved := repo.current.Payload.SharedModels.ModelPurposes
	require.NotContains(t, saved, ArtworkPurpose)
	require.Equal(t, opt.Reference, saved[GenerationDefault].Reference)
	require.Equal(t, 1, repo.commits)
}
