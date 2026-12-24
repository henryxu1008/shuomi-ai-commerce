package imageagentworker

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity/aiidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
)

type platformGRSaiQualificationFixture struct {
	d.SharedCategoryReader
	qualification d.ModelQualification
}

func (f platformGRSaiQualificationFixture) ReadPlatformGRSaiProductImage(_ context.Context, org string) (d.ModelQualification, string, error) {
	q := f.qualification
	q.OrganizationID = org
	return q, q.ProfileVersion, nil
}

func (f platformGRSaiQualificationFixture) ReadPlatformGRSaiAutoFill(ctx context.Context, org string) (d.ModelQualification, string, error) {
	return f.ReadPlatformGRSaiProductImage(ctx, org)
}

func syntheticPlatformGRSaiFactory(binding string) (generationProviderFactory, *platformImageSecretFixture, imageagent.ImageRouteSelection) {
	connection := aicapability.ScopedCommandID("uc-", "platform-image-fixture", credential.PlatformOwner, "admin", "grsai")
	m := (credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: "grsai", Channel: aicapability.GRSaiPlatformImageChannel,
		Region: "cn", Account: "fixture", BaseURL: aicapability.GRSaiProductImageChinaBaseURL, Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	secrets := &platformImageSecretFixture{secret: credential.Secret{Metadata: m, APIKey: "synthetic-only"}}
	const model = aicapability.GRSaiFlareProductImageModel
	const price = "grsai-price-fixture"
	const revision = "grsai-option-fixture"
	billing := imageagent.ImageBilling{
		OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, Model: model, Channel: aicapability.GRSaiPlatformImageChannel,
			Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, FXVersion: "cny", PriceVersion: price,
			UsageVersion: aicapability.GRSaiImageCountV1, Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000}},
		UsageBound:           aicapability.BillableModelUsage{MappingVersion: aicapability.GRSaiImageCountV1, Complete: true, OutputImageItems: 1},
		BoundEvidenceVersion: aicapability.GRSaiProductImageProtocol,
	}
	reader := platformGRSaiQualificationFixture{qualification: d.ModelQualification{Ready: true, CredentialOwner: credential.PlatformOwner,
		Category: d.ModelCategoryImage, Price: billing.OfficialTariff, ProfileVersion: revision,
		Reference: d.ModelBindingReference{ID: binding, Version: "published"},
		Image: &d.ImageProfile{ConnectionID: connection, Provider: "grsai", Model: model, Protocol: aicapability.GRSaiProductImageProtocol,
			EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference, ConfigurationVersion: revision,
			DeadlineSeconds: 30, PriceVersion: price, Points: 13_000_000, Billing: billing},
	}}
	factory := generationProviderFactory{current: reader, credentials: organizationCredentialAdmission{resolver: secrets},
		price: config.ImageAgentGenerationConfig{Enabled: true, UnitVersion: aicapability.AIPointMicrounitV1, MaximumMicropoints: 15_000_000, PlatformDefaultProductImage: true}}
	return factory, secrets, imageagent.ImageRouteSelection{BindingID: binding, RevisionID: revision}
}

func TestPlatformGRSaiQuoteAndSendKeepThePlatformCredentialSeparate(t *testing.T) {
	ctx := aiidentity.WithIdentity(syntheticGenerationContext(), aiidentity.Identity{TenantID: "org-1", UserID: "actor"})
	factory, secrets, selection := syntheticPlatformGRSaiFactory(d.PlatformGRSaiProductImageBinding)
	cfg, quote, err := factory.resolve(ctx, &selection)
	require.NoError(t, err)
	require.Empty(t, cfg.APIKey)
	require.Empty(t, secrets.reads)
	require.True(t, quote.ImageQuote().UsesPlatformGRSaiProductImage())
	require.EqualValues(t, 13_000_000, quote.Points)
	require.Equal(t, 3, quote.ImageQuote().ProductImageReferenceLimit())
	opaque := selection
	opaque.RevisionID = "stale"
	_, _, err = factory.resolveForSend(ctx, &opaque)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	require.Empty(t, secrets.reads)
	cfg, original, err := factory.resolveForSend(ctx, &selection)
	require.NoError(t, err)
	require.Equal(t, "synthetic-only", cfg.APIKey)
	require.Equal(t, quote, original)
	require.Equal(t, []string{credential.PlatformOwner}, secrets.reads)
	secrets.secret.Metadata.Channel = credential.GRSaiImageChannel
	_, _, err = factory.resolveForSend(ctx, &selection)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
}

type autoFillClaimReader struct {
	imageagent.GenerationFactRepository
	fact imageagent.GenerationFact
}

func (f *autoFillClaimReader) ReadGenerationFact(_ context.Context, id imageagent.SlotExternalEffectIdentity) (imageagent.GenerationFact, error) {
	if f.fact.Intent.Identity != id {
		return imageagent.GenerationFact{}, imageagent.ErrCommandBlocked
	}
	return f.fact, nil
}

func TestProtectedFlareDispatchChecksAuthorityBeforeCredentialAndAtPOST(t *testing.T) {
	ctx := syntheticGenerationContext()
	factory, secrets, route := syntheticPlatformGRSaiFactory(d.PlatformGRSaiAutoFillBinding)
	factory.price.PlatformImageActualUsageDebit = true
	factory.profile = synchronousEditProfile{}
	id := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: "org-1", UserID: "actor",
		MemberID: "member", RunID: "fixture-run", BusinessTaskID: "fixture-business-task"}
	input := imageagent.SlotExecutionInput{TenantID: id.TenantID, UserID: id.UserID, RunID: id.RunID, OrganizationIdentity: id,
		PlanRevision: 1, Attempt: 1, TargetPlatform: "product", Slot: imageagent.Slot{ID: "authorized-slot"},
		ImageSet: &imageagent.ImageSetPlan{Route: &route, Target: imageagent.ImageTarget{Platform: "product"},
			Source: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceListing, OwnProduct: true}}}
	observe := func(context.Context, imageagent.GenerationSuccess) error { return nil }
	var requests []string
	reply := `{"id":"fixture-original-task","status":"running"}`
	factory.providerHTTPClient = &http.Client{Transport: qwenFactoryTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "Bearer synthetic-only", req.Header.Get("Authorization"))
		requests = append(requests, req.Method+" "+req.URL.RequestURI())
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	factory.authorizeAutoFill = (imageSetGenerationAuthorizer{}).authorizeAutoFillSlot
	_, err := factory.prepare(ctx, input, observe)
	require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
	require.Empty(t, secrets.reads, "the manual input cannot read the protected credential")
	_, _, err = factory.resolveForSend(ctx, &route)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	require.Empty(t, requests)

	input.ImageSet.Autonomous = &imageagent.AutonomousImageGrant{SettlementVersion: imageagent.ImageGenerationDirectSettlementV1}
	blocked := false
	var allowedChecksBeforeRevocation int
	factory.authorizeAutoFill = func(_ context.Context, got imageagent.SlotExecutionInput) error {
		require.Equal(t, input, got)
		if blocked {
			return imageagent.ErrCommandBlocked
		}
		if allowedChecksBeforeRevocation > 0 {
			allowedChecksBeforeRevocation--
			blocked = allowedChecksBeforeRevocation == 0
		}
		return nil
	}
	facts := &autoFillClaimReader{}
	factory.facts = facts
	prepared, err := factory.prepare(ctx, input, observe)
	require.NoError(t, err)
	require.Empty(t, secrets.reads, "preflight and quotation must not load the key")
	post := func() (string, error) {
		return prepared.ProviderUsage.StartProductImage(ctx, "synthetic product", []byte{0xff, 0xd8, 0xff, 0xe0, 0, 1})
	}
	requireNoPOST := func() {
		t.Helper()
		_, err := post()
		var rejected *imageagent.ProviderDispatchError
		require.ErrorAs(t, err, &rejected)
		require.Equal(t, imageagent.ProviderRejectedBeforeEffect, rejected.State)
		require.Empty(t, requests)
	}
	requireNoPOST()

	q := prepared.Metadata.ImageQuote()
	original := imageagent.GenerationIntent{Identity: imageagent.SlotExternalEffectIdentity{
		RunScope:     imageagent.RunScope{TenantID: id.TenantID, OwnerUserID: id.UserID, RunID: id.RunID},
		PlanRevision: input.PlanRevision, SlotID: input.Slot.ID, Attempt: input.Attempt},
		MemberID: id.MemberID, InputProtocol: imageagent.ImageSetSchema,
		InputDigest:       imageagent.ImageGenerationInputDigestFromFingerprint(imageagent.SlotExecutionFingerprint(input)),
		SettlementVersion: imageagent.ImageGenerationDirectSettlementV1,
		Provider:          q.Provider, Protocol: q.Protocol, Model: q.Model, RouteReference: q.RouteReference,
		CredentialReference: q.CredentialReference, ConnectionID: q.ConnectionID, ConfigurationVersion: q.ConfigurationVersion,
		Resolution: q.Resolution, Quality: q.Quality, PriceVersion: q.PriceVersion, Points: q.Points, Billing: q.Billing,
		BillingMode: q.BillingMode, ConfiguredMaximumReferences: q.ConfiguredMaximumReferences}
	facts.fact = imageagent.GenerationFact{Intent: original, State: imageagent.GenerationDispatchStarted}
	facts.fact.Intent.InputDigest = strings.Repeat("f", 64)
	requireNoPOST()
	facts.fact.Intent = original
	blocked = true
	requireNoPOST()
	require.Empty(t, secrets.reads)
	blocked = false

	allowedChecksBeforeRevocation = 1
	requireNoPOST()
	require.Equal(t, []string{credential.PlatformOwner}, secrets.reads, "the final POST check must see revocation after acquiring the key")
	blocked = false

	task, err := post()
	require.NoError(t, err)
	require.Equal(t, "fixture-original-task", task)
	require.Equal(t, []string{"POST /v1/api/generate"}, requests)

	// Withdrawal blocks new sends. The accepted request remains readable
	// against the original credential and provider task number.
	factory.current = nil
	blocked = true
	result, err := factory.readAcceptedGRSaiImage(ctx, original, task)
	require.NoError(t, err)
	require.Equal(t, task, result.TaskID)
	require.Equal(t, []string{"POST /v1/api/generate", "GET /v1/api/result?id=fixture-original-task"}, requests)
}
