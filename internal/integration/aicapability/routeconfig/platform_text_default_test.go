package routeconfiguration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestPlatformTextTitleChecksEachEnterpriseBeforeReadingCredentials(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	ctx := t.Context()
	repo.meta.Account = "synthetic-payer"
	repo.meta = repo.meta.WithIdentity()
	target, err := service.bailianVerificationTarget(ctx, repo.meta.ConnectionID, governed.BailianVerificationNormalCap)
	require.NoError(t, err)
	profile := aicapability.ModelProfile{
		PromptVersion: agentconfig.BailianScopedContentPromptVersion, OutputSchemaVersion: agentconfig.ContentActionVersion,
		MaximumPromptTokens: 8192, MaximumCompletionTokens: 256, MaximumInputBytes: 8192,
		MaximumOutputBytes: 8192, DeadlineBound: time.Second,
	}
	policy, err := bailianPilotPolicy(profile, target, aicapability.OperationProductContentDecision,
		"title-fixture", governed.BailianResponsesPolicy, "fixture-initial-route", 10_000_000, 1_000_000_000)
	require.NoError(t, err)
	policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion = "", ""
	const defaultVersion = "shared-text-fixture"
	at := service.Catalog.now().Add(time.Minute)
	ref := d.PlatformTextDefaultReference(defaultVersion)
	platform := d.PlatformTextDefault{Enabled: true, Profile: policy.Profile, PriceID: target.priceID, ValidUntil: at,
		Policy: aicapability.SharedPlatformSendPolicy{Account: repo.meta.Account, Window: time.Minute, MaxInFlight: 1, ActualLimitMicropoints: 1_000_000}}
	put := func(scope d.Scope, id string, payload d.Payload) {
		t.Helper()
		require.True(t, scope.Valid())
		repo.heads[scope] = d.Revision{Scope: scope, ID: id, SchemaVersion: 1, Payload: payload}
	}
	put(d.PlatformTextDefaultScope(), defaultVersion, d.Payload{PlatformTextDefault: &platform})
	for _, org := range []string{"enterprise-a", "enterprise-b"} {
		grant := &d.PlatformTextTitleGrant{Enabled: true, Model: ref, PublicationRevision: defaultVersion, ValidUntil: at}
		put(d.PlatformTextTitleScope(org), "grant-"+org, d.Payload{PlatformTextTitleGrant: grant})
	}
	credentials := &textDefaultSecretSpy{source: repo}
	_, _, err = service.ReadPlatformTextTitle(ctx, "enterprise-a")
	require.ErrorIs(t, err, d.ErrUnavailable, "default composition remains off")
	service.IsolatedPlatformTextTitle = &IsolatedPlatformTextTitle{ConnectionID: repo.meta.ConnectionID}
	a, payerA, err := service.ReadPlatformTextTitle(ctx, "enterprise-a")
	require.NoError(t, err)
	b, payerB, err := service.ReadPlatformTextTitle(ctx, "enterprise-b")
	require.NoError(t, err)
	require.Equal(t, payerA, payerB)
	require.Equal(t, a.CredentialVersion, b.CredentialVersion)
	require.Equal(t, a.OfficialTariff, b.OfficialTariff)
	require.NotEqual(t, a.RoutingPolicyVersion, b.RoutingPolicyVersion)
	require.Zero(t, credentials.reads)
	input := aicapability.TextInputIdentity{OrganizationID: "enterprise-a", ActorID: "actor", MemberID: "member",
		BusinessTaskID: "task", AgentRunID: "run", InvocationID: "run:1", Operation: aicapability.OperationProductContentDecision, Profile: a}
	_, err = service.ResolvePlatformTextTitle(ctx, input, credentials)
	require.ErrorIs(t, err, governed.ErrNotDispatched, "missing Workbench authorization must block credential access")
	require.Zero(t, credentials.reads)
	authorized := true
	service.IsolatedPlatformTextTitle.Authorize = func(_ context.Context, live aicapability.TextInputIdentity) error {
		if !authorized || live.OrganizationID != input.OrganizationID || live.ActorID != input.ActorID ||
			live.MemberID != input.MemberID || live.BusinessTaskID != input.BusinessTaskID ||
			live.AgentRunID != input.AgentRunID || live.InvocationID != input.InvocationID {
			return d.ErrUnavailable
		}
		return nil
	}
	forged := input
	forged.AgentRunID = "another-valid-run"
	_, err = service.ResolvePlatformTextTitle(ctx, forged, credentials)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	authorized = false
	_, err = service.ResolvePlatformTextTitle(ctx, input, credentials)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	require.Zero(t, credentials.reads, "unproven or revoked business authorization cannot read any credential")
	authorized = true
	wrong := input
	wrong.Operation = aicapability.OperationAIWorkbenchChatPlan
	_, err = service.ResolvePlatformTextTitle(ctx, wrong, credentials)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	wrong = input
	wrong.Profile = b
	_, err = service.ResolvePlatformTextTitle(ctx, wrong, credentials)
	require.ErrorIs(t, err, governed.ErrNotDispatched, "enterprise A cannot use enterprise B's frozen qualification")
	require.Zero(t, credentials.reads)
	route, err := service.ResolvePlatformTextTitle(ctx, input, credentials)
	require.NoError(t, err)
	require.Equal(t, a, route.Profile)
	require.Equal(t, 1, credentials.reads)

	t.Run("description uses a separate grant and the same payer", func(t *testing.T) {
		scopeA, scopeB := d.PlatformTextDescriptionScope("enterprise-a"), d.PlatformTextDescriptionScope("enterprise-b")
		grant := d.PlatformTextPurposeGrant{Enabled: true, Model: ref, PublicationRevision: defaultVersion, ValidUntil: at}
		for _, scope := range []d.Scope{scopeA, scopeB} {
			put(scope, "description-"+scope.OrganizationID, d.Payload{PlatformTextDescriptionGrant: &grant})
		}
		_, _, err := service.ReadPlatformTextDescription(ctx, scopeA.OrganizationID)
		require.ErrorIs(t, err, d.ErrUnavailable, "a persisted grant does not enable the default assembly")
		reads := &textDefaultSecretSpy{source: repo}
		description := input
		description.Profile.AdapterPolicyVersion = governed.BailianResponsesPolicy
		description.Profile.PromptVersion = agentconfig.NativeDescriptionPromptVersion
		description.Profile.OutputSchemaVersion = agentconfig.NativeDescriptionOutputSchemaVersion
		_, err = service.ResolvePlatformTextDescription(ctx, description, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		require.Zero(t, reads.reads, "the title callback is insufficient")

		checked := 0
		service.IsolatedPlatformTextTitle.AuthorizeDescription = func(_ context.Context, live aicapability.TextInputIdentity) error {
			checked++
			if live.AgentRunID != input.AgentRunID || live.ActorID != input.ActorID || live.MemberID != input.MemberID ||
				live.BusinessTaskID != input.BusinessTaskID || live.InvocationID != input.InvocationID {
				return d.ErrUnavailable
			}
			return nil
		}
		t.Cleanup(func() { service.IsolatedPlatformTextTitle.AuthorizeDescription = nil })

		put(scopeA, "wrong-purpose", d.Payload{PlatformTextTitleGrant: &grant})
		_, err = service.ResolvePlatformTextDescription(ctx, description, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		require.Equal(t, 1, checked)
		require.Zero(t, reads.reads, "the title grant does not grant description even with an authorized identity")
		put(scopeA, "description-a", d.Payload{PlatformTextDescriptionGrant: &grant})

		descriptionA, descriptionPayerA, err := service.ReadPlatformTextDescription(ctx, scopeA.OrganizationID)
		require.NoError(t, err)
		descriptionB, descriptionPayerB, err := service.ReadPlatformTextDescription(ctx, scopeB.OrganizationID)
		require.NoError(t, err)
		require.Zero(t, reads.reads)
		require.Equal(t, payerA, descriptionPayerA)
		require.Equal(t, payerB, descriptionPayerB)
		require.Equal(t, a.ConnectionID, descriptionA.ConnectionID)
		require.Equal(t, a.OfficialTariff, descriptionA.OfficialTariff)
		require.NotEqual(t, a.RoutingPolicyVersion, descriptionA.RoutingPolicyVersion)
		require.NotEqual(t, descriptionB.RoutingPolicyVersion, descriptionA.RoutingPolicyVersion)
		require.Equal(t, agentconfig.NativeDescriptionPromptVersion, descriptionA.PromptVersion)
		require.Equal(t, agentconfig.NativeDescriptionOutputSchemaVersion, descriptionA.OutputSchemaVersion)
		require.Equal(t, governed.BailianResponsesPolicy, descriptionA.AdapterPolicyVersion)

		description.Profile = descriptionA
		forged := description
		forged.AgentRunID = "another-valid-run"
		_, err = service.ResolvePlatformTextDescription(ctx, forged, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		forged = description
		forged.Profile = descriptionB
		_, err = service.ResolvePlatformTextDescription(ctx, forged, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		_, err = service.ResolvePlatformTextTitle(ctx, description, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		sellingPoints := description
		sellingPoints.Profile.PromptVersion = agentconfig.NativeSellingPointsPromptVersion
		sellingPoints.Profile.OutputSchemaVersion = agentconfig.NativeSellingPointsOutputSchemaVersion
		_, err = service.ResolvePlatformTextDescription(ctx, sellingPoints, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		require.Zero(t, reads.reads)

		route, err := service.ResolvePlatformTextDescription(ctx, description, reads)
		require.NoError(t, err)
		require.Equal(t, descriptionA, route.Profile)
		require.Equal(t, 1, reads.reads)
		choiceScope := d.Scope{OrganizationID: scopeA.OrganizationID, Capability: d.SharedModelCapability}
		put(choiceScope, "stale-description-choice", d.Payload{SharedModels: &d.SharedModelSelection{
			SchemaVersion: 2, UnitVersion: aicapability.AIPointMicrounitV1,
			Text: d.PlatformTextDefaultReference("expired-release"),
		}})
		_, err = service.ResolvePlatformTextDescription(ctx, description, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		require.Equal(t, 1, reads.reads, "an invalid explicit choice must not fall back to the platform default")
		delete(repo.heads, choiceScope)

		disabled := grant
		disabled.Enabled = false
		put(scopeA, "description-revoked-a", d.Payload{PlatformTextDescriptionGrant: &disabled})
		_, err = service.ResolvePlatformTextDescription(ctx, description, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		titleStillQualified, _, err := service.ReadPlatformTextTitle(ctx, scopeA.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, a, titleStillQualified, "the original title revision is unchanged by description withdrawal")
		otherStillQualified, _, err := service.ReadPlatformTextDescription(ctx, scopeB.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, descriptionB, otherStillQualified)
		require.Equal(t, 1, reads.reads)
	})

	t.Run("selling points require independent enterprise authorization", func(t *testing.T) {
		sellingA := d.PlatformTextSellingPointsScope("enterprise-a")
		sellingB := d.PlatformTextSellingPointsScope("enterprise-b")
		grant := &d.PlatformTextPurposeGrant{Enabled: true, PublicationRevision: defaultVersion, Model: ref, ValidUntil: at}
		put(d.PlatformTextDescriptionScope(sellingA.OrganizationID), "description-control-a", d.Payload{PlatformTextDescriptionGrant: grant})
		put(d.PlatformTextDescriptionScope(sellingB.OrganizationID), "description-control-b", d.Payload{PlatformTextDescriptionGrant: grant})
		put(sellingA, "selling-a", d.Payload{PlatformTextSellingPointsGrant: grant})
		_, _, err := service.ReadPlatformTextSellingPoints(ctx, sellingA.OrganizationID)
		require.ErrorIs(t, err, d.ErrUnavailable, "a persisted grant alone does not enable selling points")
		service.IsolatedPlatformTextTitle.AuthorizeDescription = service.IsolatedPlatformTextTitle.Authorize
		service.IsolatedPlatformTextTitle.AuthorizeSellingPoints = func(_ context.Context, live aicapability.TextInputIdentity) error {
			if live.AgentRunID != input.AgentRunID || live.ActorID != input.ActorID ||
				live.MemberID != input.MemberID || live.BusinessTaskID != input.BusinessTaskID || live.InvocationID != input.InvocationID {
				return d.ErrUnavailable
			}
			return nil
		}
		t.Cleanup(func() {
			service.IsolatedPlatformTextTitle.AuthorizeDescription = nil
			service.IsolatedPlatformTextTitle.AuthorizeSellingPoints = nil
		})
		desc, descPolicy, err := service.ReadPlatformTextDescription(ctx, sellingA.OrganizationID)
		require.NoError(t, err)
		_, _, err = service.ReadPlatformTextSellingPoints(ctx, sellingB.OrganizationID)
		require.ErrorIs(t, err, d.ErrNotFound, "existing title and description grants cannot authorize selling points")

		selling, sellingPolicy, err := service.ReadPlatformTextSellingPoints(ctx, sellingA.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, payerA, sellingPolicy)
		require.Equal(t, descPolicy, sellingPolicy)
		require.Equal(t, a.CredentialVersion, selling.CredentialVersion)
		require.Equal(t, a.OfficialTariff, selling.OfficialTariff)
		require.Equal(t, governed.BailianResponsesPolicy, selling.AdapterPolicyVersion)
		require.Equal(t, agentconfig.NativeSellingPointsPromptVersion, selling.PromptVersion)
		require.Equal(t, agentconfig.NativeSellingPointsOutputSchemaVersion, selling.OutputSchemaVersion)
		require.NotEqual(t, a.RoutingPolicyVersion, selling.RoutingPolicyVersion)
		require.NotEqual(t, desc.RoutingPolicyVersion, selling.RoutingPolicyVersion)

		reads := &textDefaultSecretSpy{source: repo}
		sellingInput := input
		sellingInput.Profile = selling
		invalid := sellingInput
		invalid.OrganizationID = sellingB.OrganizationID
		_, err = service.ResolvePlatformTextSellingPoints(ctx, invalid, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		invalid = sellingInput
		invalid.AgentRunID = "wrong-run"
		_, err = service.ResolvePlatformTextSellingPoints(ctx, invalid, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		invalid = sellingInput
		invalid.Profile = desc
		_, err = service.ResolvePlatformTextSellingPoints(ctx, invalid, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		_, err = service.ResolvePlatformTextTitle(ctx, sellingInput, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		_, err = service.ResolvePlatformTextDescription(ctx, sellingInput, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		require.Zero(t, reads.reads)

		choiceScope := d.Scope{OrganizationID: sellingA.OrganizationID, Capability: d.SharedModelCapability}
		put(choiceScope, "stale-selling-choice", d.Payload{SharedModels: &d.SharedModelSelection{
			SchemaVersion: 2, UnitVersion: aicapability.AIPointMicrounitV1,
			Text: d.PlatformTextDefaultReference("expired-release"),
		}})
		_, err = service.ResolvePlatformTextSellingPoints(ctx, sellingInput, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		require.Zero(t, reads.reads)
		delete(repo.heads, choiceScope)
		route, err := service.ResolvePlatformTextSellingPoints(ctx, sellingInput, reads)
		require.NoError(t, err)
		require.Equal(t, selling, route.Profile)
		require.Equal(t, 1, reads.reads)

		put(sellingB, "selling-b", d.Payload{PlatformTextSellingPointsGrant: grant})
		otherSelling, otherPolicy, err := service.ReadPlatformTextSellingPoints(ctx, sellingB.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, sellingPolicy, otherPolicy)
		require.NotEqual(t, selling.RoutingPolicyVersion, otherSelling.RoutingPolicyVersion)
		disabled := *grant
		disabled.Enabled = false
		put(sellingA, "selling-revoked-a", d.Payload{PlatformTextSellingPointsGrant: &disabled})
		_, err = service.ResolvePlatformTextSellingPoints(ctx, sellingInput, reads)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		titleAfter, _, err := service.ReadPlatformTextTitle(ctx, sellingA.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, a, titleAfter)
		descAfter, _, err := service.ReadPlatformTextDescription(ctx, sellingA.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, desc, descAfter)
		otherAfter, _, err := service.ReadPlatformTextSellingPoints(ctx, sellingB.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, otherSelling, otherAfter)
		require.Equal(t, 1, reads.reads)
	})

	scopeA := d.PlatformTextTitleScope("enterprise-a")
	rev := repo.heads[scopeA]
	rev.Payload.PlatformTextTitleGrant.Enabled = false
	_, err = service.ResolvePlatformTextTitle(ctx, input, credentials)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	stillQualified, _, err := service.ReadPlatformTextTitle(ctx, "enterprise-b")
	require.NoError(t, err)
	require.Equal(t, b, stillQualified)
	require.Equal(t, 1, credentials.reads)
	require.ErrorIs(t, service.CheckLegacyTextConnection(credential.PlatformOwner, platform.Profile.ConnectionID), d.ErrNeedsConfiguration)
	platform.Enabled = false
	require.ErrorIs(t, service.CheckLegacyTextConnection(credential.PlatformOwner, platform.Profile.ConnectionID), d.ErrNeedsConfiguration,
		"withdrawing the publication cannot make its connection available to legacy aliases")
	platform.Enabled = true
	originalConnection := platform.Profile.ConnectionID
	platform.Profile.ConnectionID = aicapability.ScopedCommandID("uc-", "other-platform-connection", credential.PlatformOwner, "admin", "fixture")
	_, _, err = service.ReadPlatformTextTitle(ctx, "enterprise-b")
	require.ErrorIs(t, err, d.ErrUnavailable, "the isolated publication cannot switch protected connections")
	require.ErrorIs(t, service.CheckLegacyTextConnection(credential.PlatformOwner, originalConnection), d.ErrNeedsConfiguration,
		"a different current publication cannot expose the original protected connection")
	platform.Profile.ConnectionID = originalConnection

	orgB := d.Scope{OrganizationID: "enterprise-b", Capability: d.SharedModelCapability}
	channel := repo.heads[d.PlatformChannelScope(repo.meta.ConnectionID)].Payload.PlatformChannel
	channel.TextModels[0].Organizations = []string{"enterprise-b"}
	explicit := channel.TextModels[0].Reference(repo.meta.ConnectionID)
	repo.heads[d.PlatformTextTitleScope("enterprise-b")].Payload.PlatformTextTitleGrant.Model = explicit
	selection := &d.SharedModelSelection{SchemaVersion: 2, UnitVersion: aicapability.AIPointMicrounitV1, Text: explicit}
	put(orgB, "enterprise-text-choice", d.Payload{SharedModels: selection})
	selected, _, err := service.ReadPlatformTextTitle(ctx, "enterprise-b")
	require.NoError(t, err, "an explicit current channel choice can use the same qualified model")
	require.Equal(t, b, selected)
	selection.Text.Version = "expired-choice"
	_, _, err = service.ReadPlatformTextTitle(ctx, "enterprise-b")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	choiceError := errors.New("choice read failed")
	service.Reader = textChoiceFailureReader{CurrentReader: repo, scope: orgB, err: choiceError}
	_, _, err = service.ReadPlatformTextTitle(ctx, "enterprise-b")
	require.ErrorIs(t, err, choiceError)
	require.Equal(t, 1, credentials.reads)
}

type textDefaultSecretSpy struct {
	source credential.SecretReader
	reads  int
}

func (s *textDefaultSecretSpy) Resolve(ctx context.Context, org, connection, reference string) (credential.Secret, error) {
	s.reads++
	return s.source.Resolve(ctx, org, connection, reference)
}

type textChoiceFailureReader struct {
	d.CurrentReader
	scope d.Scope
	err   error
}

func (r textChoiceFailureReader) Current(ctx context.Context, scope d.Scope) (d.Revision, error) {
	if scope == r.scope {
		return d.Revision{}, r.err
	}
	return r.CurrentReader.Current(ctx, scope)
}
