package routeconfiguration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

type bailianVerificationFixture struct {
	d.Repository
	meta                credential.Metadata
	heads               map[d.Scope]d.Revision
	lostAcknowledgement string
}

func (f *bailianVerificationFixture) Current(_ context.Context, scope d.Scope) (d.Revision, error) {
	if rev, ok := f.heads[scope]; ok {
		return rev, nil
	}
	return d.Revision{}, d.ErrNotFound
}

func (f *bailianVerificationFixture) Publish(_ context.Context, cmd d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	prior := f.heads[cmd.Scope].ID
	if prior == "" {
		prior = d.NoRevision
	}
	if prior != cmd.Input.ExpectedRevision {
		return d.Revision{}, d.ErrConflict
	}
	id := uuid.NewString()
	payload, err := build(f, id)
	if err != nil {
		return d.Revision{}, err
	}
	// Model the durable serialized claim as a separate value.
	claim := *payload.BailianVerification
	payload.BailianVerification = &claim
	rev := d.Revision{ID: id, Scope: cmd.Scope, Fingerprint: cmd.Fingerprint, Payload: payload, PublishedAt: time.Now().UTC()}
	f.heads[cmd.Scope] = rev
	if cmd.Key == f.lostAcknowledgement {
		return d.Revision{}, d.ErrOutcomeUnknown
	}
	return rev, nil
}

func (f *bailianVerificationFixture) Metadata(_ context.Context, org, id string) (credential.Metadata, error) {
	if org != f.meta.OrganizationID || id != f.meta.ConnectionID {
		return credential.Metadata{}, credential.ErrNotFound
	}
	return f.meta, nil
}

func (f *bailianVerificationFixture) Resolve(_ context.Context, org, id, reference string) (credential.Secret, error) {
	if org != credential.PlatformOwner || id != f.meta.ConnectionID || reference != f.meta.Reference {
		return credential.Secret{}, credential.ErrNotFound
	}
	return credential.Secret{Metadata: f.meta, APIKey: "fixture"}, nil
}

func newBailianVerificationFixture(t *testing.T) (*PlatformChannels, *bailianVerificationFixture) {
	t.Helper()
	connection := aicapability.ScopedCommandID("uc-", "bailian-verification", credential.PlatformOwner, "admin", "fixture")
	meta := credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: credential.BailianResponsesProvider,
		Channel: credential.BailianResponsesChannel, Region: credential.BailianResponsesRegion, BaseURL: "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
		Revision: 1, Enabled: true, KeyPresent: true}.WithIdentity()
	now := time.Now().UTC()
	snapshot, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{{
		ID: "beijing-qwen", PlatformConnectionID: connection, Provider: "qwen", Region: meta.Region, Channel: meta.Channel, Model: credential.BailianResponsesModel,
		Currency: "CNY", ServiceType: "standard-sync", UsageVersion: aicapability.ReferenceTextTotalsV1,
		Rates: aicapability.OfficialModelRates{InputText: 10_000_000, OutputText: 30_000_000}, SourceURL: "https://help.aliyun.com/zh/model-studio/qwen4-max",
		VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour),
	}}}, "bailian-price", nil, now)
	require.NoError(t, err)
	scope := d.PlatformChannelScope(connection)
	release := d.PlatformChannel{ConnectionID: connection}
	require.NoError(t, release.SetTextModel(d.PlatformTextModelInput{PriceID: "beijing-qwen", Model: credential.BailianResponsesModel}, "draft-1"))
	f := &bailianVerificationFixture{meta: meta, heads: map[d.Scope]d.Revision{
		d.PlatformPricesScope(): {ID: "bailian-price", Scope: d.PlatformPricesScope(), SchemaVersion: 1, Payload: d.Payload{PlatformPrices: &snapshot}},
		scope:                   {ID: "draft-1", Scope: scope, SchemaVersion: 1, Payload: d.Payload{PlatformChannel: &release}},
	}}
	managed := &ManagedDefinitions{Metadata: f, Registrations: platformImageRegistrations{registration: credential.Registration{
		OrganizationID: credential.PlatformOwner, ConnectionID: connection, Template: credential.BailianResponsesTemplate,
	}}}
	catalog := &SharedCatalog{Managed: managed, Prices: &d.PlatformPricesService{Repository: f}}
	return &PlatformChannels{BailianResponsesRegistration: true, Reader: f, Writer: f, Catalog: catalog, VerificationSecrets: f}, f
}

func TestBailianVerificationRetainsUsageWhenAuthorityIsWithdrawnBeforeSecondSend(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	ctx := context.Background()
	allowed := true
	authorize := func(context.Context) bool { return allowed }
	count := 0
	probe := func(ctx context.Context, _, _ string, capped bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		if capped {
			require.ErrorIs(t, gate(ctx), ErrModelQueryForbidden)
			return governed.BailianVerificationObservation{}
		}
		require.NoError(t, gate(ctx))
		count++
		allowed = false
		return governed.BailianVerificationObservation{Sent: true, Passed: true, UsageKnown: true, InputTokens: 50, OutputTokens: 20}
	}
	_, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, authorize, probe)
	require.ErrorIs(t, err, ErrModelQueryForbidden)
	allowed = true
	result, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, authorize, probe)
	require.NoError(t, err)
	require.Equal(t, "not-verified", result.Status)
	require.Equal(t, &BailianVerificationUsage{InputTokens: 50, OutputTokens: 20, ReferenceCostMicros: 1100}, result.Normal)
	require.Nil(t, result.Capped)
	require.Equal(t, 1, count)
}

func TestBailianVerificationLosingClaimAcknowledgementSendsNothing(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	repo.lostAcknowledgement = "start"
	ctx := context.Background()
	authorize := func(context.Context) bool { return true }
	probe := func(context.Context, string, string, bool, func(context.Context) error) governed.BailianVerificationObservation {
		t.Fatal("cannot send without an acknowledged new claim")
		return governed.BailianVerificationObservation{}
	}
	_, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, authorize, probe)
	require.ErrorIs(t, err, d.ErrOutcomeUnknown)
	result, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, authorize, probe)
	require.NoError(t, err)
	require.Equal(t, "checking", result.Status)
}

func TestBailianVerificationStoresKnownUsageBeforeSecondSend(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	repo.lostAcknowledgement = "normal"
	ctx := context.Background()
	authorize := func(context.Context) bool { return true }
	count := 0
	probe := func(ctx context.Context, _, _ string, capped bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		require.False(t, capped)
		require.NoError(t, gate(ctx))
		count++
		return governed.BailianVerificationObservation{Sent: true, Passed: true, UsageKnown: true, InputTokens: 50, OutputTokens: 20}
	}
	_, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, authorize, probe)
	require.ErrorIs(t, err, d.ErrOutcomeUnknown)
	result, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, authorize, probe)
	require.NoError(t, err)
	require.Equal(t, "checking", result.Status)
	require.Equal(t, &BailianVerificationUsage{InputTokens: 50, OutputTokens: 20, ReferenceCostMicros: 1100}, result.Normal)
	require.Nil(t, result.Capped)
	require.Equal(t, 1, count)
}
