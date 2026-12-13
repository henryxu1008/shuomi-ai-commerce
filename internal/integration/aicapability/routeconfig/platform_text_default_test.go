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
