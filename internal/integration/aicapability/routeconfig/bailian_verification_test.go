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

func TestBailianDescriptionPilotRequiresBothPurposeBudgetsAndExactVerification(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	scope := BailianDescriptionPilotScope{OrganizationID: "org-trial", MemberID: "member-trial", ConversationID: uuid.NewString(), CommandKey: uuid.NewString()}
	grant := &BailianDescriptionPilot{Scope: scope, ConnectionID: repo.meta.ConnectionID, CredentialReference: repo.meta.Reference, EndpointDigest: repo.meta.EndpointDigest, VerificationRevision: "short-verification", StartsAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute)}
	service.DescriptionPilot = grant
	chat := aicapability.OperationAIWorkbenchChatPlan
	content := aicapability.OperationProductContentDecision
	target, err := service.bailianVerificationTarget(ctx, grant.ConnectionID, governed.BailianShortTaskNormalCap)
	require.NoError(t, err)
	anchor := governed.RoutePolicy{Profile: aicapability.ModelProfile{
		ClientName: "anchor", ProviderID: "openai", AdapterKind: "openai-compatible", ModelID: aicapability.SingleImageMiniModel,
		PromptVersion: "fixture", OutputSchemaVersion: "fixture", CredentialVersion: "fixture", RoutingPolicyVersion: "fixture",
		AdapterPolicyVersion: governed.OpenAIMiniTextAdapterPolicy, UsageMappingVersion: "openai-text-v1",
		Currency: "CNY", CostPricingVersion: "fixture", InputMicrosPerMillion: 1_000_000, OutputMicrosPerMillion: 1_000_000,
		MaximumPromptTokens: 16000, MaximumCompletionTokens: 512, MaximumInputBytes: 16 << 10, MaximumOutputBytes: 16 << 10, DeadlineBound: time.Second,
	}, AdmittedEndpointIdentityDigest: governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL), AdmittedCredentialVersion: "fixture"}
	chatScope := d.Scope{OrganizationID: scope.OrganizationID, Capability: string(chat)}
	contentScope := d.Scope{OrganizationID: scope.OrganizationID, Capability: string(content)}
	base, err := NewCatalog([]Definition{
		{Scope: chatScope, Text: &anchor, MaximumCostMicros: 100000, MaximumMicropoints: 3_612_189},
		{Scope: contentScope, Text: &anchor, MaximumCostMicros: 100000, MaximumMicropoints: 9_611_001},
	})
	require.NoError(t, err)
	service.Catalog.Managed.Catalog = base
	_, err = service.QualifyDescriptionPilot(ctx, scope)
	require.Error(t, err, "a draft channel and price cannot authorize a paid task")
	standardScope := d.BailianVerificationScope(grant.ConnectionID, grant.CredentialReference)
	sample := &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true}
	receipt := &d.BailianVerification{ConnectionID: grant.ConnectionID, CredentialReference: grant.CredentialReference, EndpointDigest: grant.EndpointDigest, Model: credential.BailianResponsesModel, Status: "verified", Normal: sample, Capped: sample, PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion}
	repo.heads[standardScope] = d.Revision{ID: "standard-verification", Scope: standardScope, Payload: d.Payload{BailianVerification: receipt}}
	_, err = service.QualifyDescriptionPilot(ctx, scope)
	require.Error(t, err, "standard verification cannot qualify non-thinking")

	shortScope := d.BailianShortTaskVerificationScope(grant.ConnectionID, grant.CredentialReference)
	shortReceipt := *receipt
	shortReceipt.Mode = d.BailianShortTaskVerificationMode
	head := d.Revision{ID: grant.VerificationRevision, Scope: shortScope, Payload: d.Payload{BailianVerification: &shortReceipt}}
	repo.heads[shortScope] = head
	for _, revisionID := range []string{"", "older-verification"} {
		unpinned := *grant
		unpinned.VerificationRevision = revisionID
		service.DescriptionPilot = &unpinned
		_, err = service.QualifyDescriptionPilot(ctx, scope)
		require.Error(t, err, "the grant must pin the current receipt")
	}
	service.DescriptionPilot = grant
	shortReceipt.Mode = ""
	_, err = service.QualifyDescriptionPilot(ctx, scope)
	require.Error(t, err, "receipt must explicitly record the mode")
	shortReceipt.Mode = d.BailianShortTaskVerificationMode

	policies, err := service.QualifyDescriptionPilot(ctx, scope)
	require.NoError(t, err)
	require.EqualValues(t, 2700, policies.Planning.Profile.MaximumPromptTokens)
	require.EqualValues(t, 6500, policies.Content.Profile.MaximumPromptTokens)
	require.EqualValues(t, 300, policies.Content.Profile.MaximumCompletionTokens)
	require.Equal(t, target.tariff, policies.Content.Profile.OfficialTariff)
	require.Equal(t, governed.BailianDescriptionPilotPolicy, policies.Planning.Profile.AdapterPolicyVersion)
	require.Equal(t, policies.Planning.Profile.AdapterPolicyVersion, policies.Content.Profile.AdapterPolicyVersion)
	_, err = NewCatalog([]Definition{{Scope: chatScope, Text: &policies.Planning, MaximumCostMicros: 100000, MaximumMicropoints: 3_612_189}})
	require.Error(t, err, "the business pilot policy cannot be configured as an ordinary candidate")

	for _, other := range []BailianDescriptionPilotScope{
		{OrganizationID: "another", MemberID: scope.MemberID, ConversationID: scope.ConversationID, CommandKey: scope.CommandKey},
		{OrganizationID: scope.OrganizationID, MemberID: "another", ConversationID: scope.ConversationID, CommandKey: scope.CommandKey},
		{OrganizationID: scope.OrganizationID, MemberID: scope.MemberID, ConversationID: scope.ConversationID, CommandKey: uuid.NewString()},
	} {
		_, err = service.QualifyDescriptionPilot(ctx, other)
		require.Error(t, err)
	}
	shortReceipt.PriceVersion = "stale-price"
	_, err = service.QualifyDescriptionPilot(ctx, scope)
	require.Error(t, err)
	shortReceipt.PriceVersion = target.tariff.PriceVersion
	contentAnchor := base.definitions[contentScope]["anchor"]
	contentAnchor.MaximumMicropoints = 0
	base.definitions[contentScope]["anchor"] = contentAnchor
	_, err = service.QualifyDescriptionPilot(ctx, scope)
	require.NoError(t, err)
	contentAnchor.MaximumMicropoints = 7_399_999
	base.definitions[contentScope]["anchor"] = contentAnchor
	_, err = service.QualifyDescriptionPilot(ctx, scope)
	require.Error(t, err, "planning must also stop when generation is over budget")

	contentAnchor.MaximumMicropoints = 9_611_001
	base.definitions[contentScope]["anchor"] = contentAnchor
	priceScope := d.PlatformPricesScope()
	prior := repo.heads[priceScope].Payload.PlatformPrices
	repriced := prior.Prices[0]
	repriced.Version = ""
	// Planning still costs 3.6 points, but one content call now costs 7.78.
	repriced.Rates = aicapability.OfficialModelRates{InputText: 11_000_000, OutputText: 21_000_000}
	prices, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{repriced}}, "new-price", prior, time.Now().UTC())
	require.NoError(t, err)
	repo.heads[priceScope] = d.Revision{ID: "new-price", Scope: priceScope, SchemaVersion: 1, Payload: d.Payload{PlatformPrices: &prices}}
	target, err = service.bailianVerificationTarget(ctx, grant.ConnectionID, governed.BailianShortTaskNormalCap)
	require.NoError(t, err)
	shortReceipt.PriceVersion = target.tariff.PriceVersion
	grant.VerificationRevision = "new-verification"
	head.ID = grant.VerificationRevision
	repo.heads[shortScope] = head
	_, err = service.QualifyDescriptionPilot(ctx, scope)
	require.Error(t, err, "a fresh verification cannot increase the trial's point budget")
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
	_, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, false, BailianVerificationIntent{Action: "start"}, authorize, probe)
	require.ErrorIs(t, err, ErrModelQueryForbidden)
	allowed = true
	result, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, false, BailianVerificationIntent{Action: "start"}, authorize, probe)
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
	_, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, false, BailianVerificationIntent{Action: "start"}, authorize, probe)
	require.ErrorIs(t, err, d.ErrOutcomeUnknown)
	result, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, false, BailianVerificationIntent{Action: "start"}, authorize, probe)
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
	_, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, false, BailianVerificationIntent{Action: "start"}, authorize, probe)
	require.ErrorIs(t, err, d.ErrOutcomeUnknown)
	result, err := service.verifyBailian(ctx, repo.meta.ConnectionID, "admin", 1, false, BailianVerificationIntent{Action: "start"}, authorize, probe)
	require.NoError(t, err)
	require.Equal(t, "checking", result.Status)
	require.Equal(t, &BailianVerificationUsage{InputTokens: 50, OutputTokens: 20, ReferenceCostMicros: 1100}, result.Normal)
	require.Nil(t, result.Capped)
	require.Equal(t, 1, count)
}

func TestBailianShortTaskVerificationStoresAndReplaysItsOwnReceipt(t *testing.T) {
	ctx := context.Background()
	service, repo := newBailianVerificationFixture(t)
	connection := repo.meta.ConnectionID
	authorize := func(context.Context) bool { return true }
	var sent []bool
	probe := func(ctx context.Context, _, _ string, capped bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		require.NoError(t, gate(ctx))
		sent = append(sent, capped)
		return governed.BailianVerificationObservation{Sent: true, Passed: true, UsageKnown: true, InputTokens: 50, OutputTokens: 32}
	}

	standard, err := service.verifyBailian(ctx, connection, "admin", 1, false, BailianVerificationIntent{Action: "start"}, authorize, probe)
	require.NoError(t, err)
	require.Empty(t, standard.Mode)
	short, err := service.BailianVerification(ctx, connection, true)
	require.NoError(t, err)
	require.Equal(t, "not-started", short.Status)
	require.Equal(t, d.BailianShortTaskVerificationMode, short.Mode)

	short, err = service.verifyBailian(ctx, connection, "admin", 1, true, BailianVerificationIntent{Action: "start"}, authorize, probe)
	require.NoError(t, err)
	require.Equal(t, "verified", short.Status)
	require.Equal(t, d.BailianShortTaskVerificationMode, short.Mode)
	replayed, err := service.verifyBailian(ctx, connection, "admin", 1, true, BailianVerificationIntent{Action: "start"}, authorize, probe)
	require.NoError(t, err)
	require.Equal(t, short, replayed)
	require.Equal(t, []bool{false, true, false, true}, sent)
	current, err := service.BailianVerification(ctx, connection, false)
	require.NoError(t, err)
	require.Equal(t, standard, current)

	shortScope := d.BailianShortTaskVerificationScope(connection, repo.meta.Reference)
	standardScope := d.BailianVerificationScope(connection, repo.meta.Reference)
	receipt := repo.heads[standardScope]
	receipt.Scope = shortScope
	repo.heads[shortScope] = receipt
	_, err = service.BailianVerification(ctx, connection, true)
	require.ErrorIs(t, err, d.ErrUnavailable)
}

func TestBailianProductPlanningVerificationReplaysAndHidesStaleReleaseEvidence(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	ctx := context.Background()
	connection := repo.meta.ConnectionID
	scope := d.BailianProductPlanningVerificationScope(connection, repo.meta.Reference)
	allow := func(context.Context) bool { return true }
	calls := 0
	probe := func(active context.Context, _, _ string, capped bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		require.False(t, capped)
		require.NoError(t, gate(active))
		claim := repo.heads[scope].Payload.BailianVerification
		require.NotEmpty(t, claim.ProbeVersion)
		require.Len(t, claim.SchemaSHA256, 64)
		require.Nil(t, claim.Capped)
		calls++
		return governed.BailianVerificationObservation{Sent: true, Passed: true, UsageKnown: true, InputTokens: 84, OutputTokens: 13, RequestID: "fixture"}
	}
	_, err := service.verifyBailianProductPlanning(ctx, connection, "admin", repo.meta.Revision, BailianVerificationIntent{Action: "start"}, allow, probe)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	require.Zero(t, calls)

	publishShortVerificationFixture(t, service, repo)
	got, err := service.verifyBailianProductPlanning(ctx, connection, "admin", repo.meta.Revision, BailianVerificationIntent{Action: "start"}, allow, probe)
	require.NoError(t, err)
	require.Equal(t, "verified", got.Status)
	require.Nil(t, got.Capped)
	require.NotNil(t, got.Evidence)
	require.Equal(t, repo.heads[scope].ID, got.Evidence.Revision)
	require.Equal(t, repo.heads[scope].Payload.BailianVerification.SchemaSHA256, got.Evidence.SchemaSHA256)
	require.NotEqual(t, "prior-short-proof", got.Evidence.Revision)
	replayed, err := service.verifyBailianProductPlanning(ctx, connection, "admin", repo.meta.Revision, BailianVerificationIntent{Action: "start"}, allow, probe)
	require.NoError(t, err)
	require.Equal(t, got, replayed)
	require.Equal(t, 1, calls)
	delete(repo.heads, d.PlatformPricesScope())
	stale, err := service.BailianProductPlanningVerification(ctx, connection)
	require.NoError(t, err)
	require.Equal(t, "verified", stale.Status)
	require.Equal(t, got.Normal, stale.Normal)
	require.Nil(t, stale.Evidence)
}

func TestBailianProductPlanningDoesNotResendAfterUncertainty(t *testing.T) {
	for _, tc := range []struct {
		name, lostAcknowledgement, status string
		observed                          governed.BailianVerificationObservation
		wantSends                         int
	}{
		{"claim committed with lost acknowledgement", "start", "checking", governed.BailianVerificationObservation{}, 0},
		{"supplier usage missing", "", "unconfirmed", governed.BailianVerificationObservation{Sent: true, RequestID: "original"}, 1},
		{"terminal committed with lost acknowledgement", "finish", "not-verified", governed.BailianVerificationObservation{Sent: true, UsageKnown: true, InputTokens: 84, OutputTokens: 13, RequestID: "original"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			service, repo := newBailianVerificationFixture(t)
			publishShortVerificationFixture(t, service, repo)
			repo.lostAcknowledgement = tc.lostAcknowledgement
			allow := func(context.Context) bool { return true }
			sends := 0
			probe := func(active context.Context, _, _ string, capped bool, gate func(context.Context) error) governed.BailianVerificationObservation {
				require.False(t, capped)
				require.NoError(t, gate(active))
				sends++
				return tc.observed
			}
			_, err := service.verifyBailianProductPlanning(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, BailianVerificationIntent{Action: "start"}, allow, probe)
			if tc.lostAcknowledgement != "" {
				require.ErrorIs(t, err, d.ErrOutcomeUnknown)
			} else {
				require.NoError(t, err)
			}
			replayed, err := service.verifyBailianProductPlanning(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, BailianVerificationIntent{Action: "start"}, allow, probe)
			require.NoError(t, err)
			require.Equal(t, tc.status, replayed.Status)
			require.Equal(t, tc.wantSends, sends)
			require.Nil(t, replayed.Evidence)
			if tc.observed.UsageKnown {
				require.NotNil(t, replayed.Normal)
				require.Equal(t, tc.observed.OutputTokens, replayed.Normal.OutputTokens)
			}
		})
	}
}

func TestBailianProductPlanningRejectsAuthorizationAndBudgetBeforeClaiming(t *testing.T) {
	ctx := context.Background()
	service, repo := newBailianVerificationFixture(t)
	prices := repo.heads[d.PlatformPricesScope()]
	price := prices.Payload.PlatformPrices.Prices[0]
	price.Version = ""
	price.Rates.InputText = 40_000_000
	snapshot, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{price}}, "higher-price", nil, time.Now())
	require.NoError(t, err)
	prices.Payload.PlatformPrices = &snapshot
	repo.heads[d.PlatformPricesScope()] = prices
	publishShortVerificationFixture(t, service, repo)
	probe := func(context.Context, string, string, bool, func(context.Context) error) governed.BailianVerificationObservation {
		t.Fatal("a denied or over-budget attempt must not reach the provider")
		return governed.BailianVerificationObservation{}
	}
	_, err = service.verifyBailianProductPlanning(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, BailianVerificationIntent{Action: "start"}, nil, probe)
	require.ErrorIs(t, err, ErrModelQueryForbidden)
	_, err = service.verifyBailianProductPlanning(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, BailianVerificationIntent{Action: "start"}, func(context.Context) bool { return true }, probe)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	require.NotContains(t, repo.heads, d.BailianProductPlanningVerificationScope(repo.meta.ConnectionID, repo.meta.Reference))
}

func publishShortVerificationFixture(t *testing.T, service *PlatformChannels, repo *bailianVerificationFixture) {
	t.Helper()
	target, err := service.bailianVerificationQuoteTarget(context.Background(), repo.meta.ConnectionID)
	require.NoError(t, err)
	scope := d.BailianShortTaskVerificationScope(repo.meta.ConnectionID, repo.meta.Reference)
	sample := &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true}
	repo.heads[scope] = d.Revision{ID: "prior-short-proof", Scope: scope, Payload: d.Payload{BailianVerification: &d.BailianVerification{
		Mode: d.BailianShortTaskVerificationMode, Status: "verified", ConnectionID: repo.meta.ConnectionID, CredentialReference: repo.meta.Reference,
		EndpointDigest: repo.meta.EndpointDigest, Model: credential.BailianResponsesModel, PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion,
		Normal: sample, Capped: sample,
	}}}
}
