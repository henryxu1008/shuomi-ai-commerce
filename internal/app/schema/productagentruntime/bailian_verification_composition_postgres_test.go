package productagentruntime

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
)

type managedVerificationFixture struct{ meta credential.Metadata }

func (f managedVerificationFixture) Metadata(context.Context, string, string) (credential.Metadata, error) {
	return f.meta, nil
}
func (f managedVerificationFixture) Resolve(context.Context, string, string, string) (credential.Secret, error) {
	return credential.Secret{Metadata: f.meta, APIKey: "fixture"}, nil
}
func (f managedVerificationFixture) Registration(context.Context, string, string) (credential.Registration, error) {
	return credential.Registration{OrganizationID: f.meta.OrganizationID, ConnectionID: f.meta.ConnectionID, Template: credential.BailianResponsesTemplate}, nil
}
func (f managedVerificationFixture) Registrations(ctx context.Context, organization string) ([]credential.Registration, error) {
	r, err := f.Registration(ctx, organization, f.meta.ConnectionID)
	return []credential.Registration{r}, err
}

type storedVerificationTransport func(*http.Request) (*http.Response, error)

func (f storedVerificationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type contendedVerificationLedger struct {
	*aistore.GormInvocationRecorder
	replica *aistore.GormInvocationRecorder
	blocker aicapability.InvocationRecord
	policy  aicapability.SharedPlatformSendPolicy
}

func (l *contendedVerificationLedger) RecordInvocation(ctx context.Context, fact aicapability.InvocationRecord) error {
	if err := l.GormInvocationRecorder.RecordInvocation(ctx, fact); err != nil {
		return err
	}
	if fact.Attempt == 1 && fact.Outcome == aicapability.InvocationSucceeded && l.blocker.InvocationID == "" {
		l.blocker = fact
		evidence := *fact.PlatformVerification
		evidence.Sent, evidence.Passed = false, false
		evidence.ClaimRevision = "isolated-competing-claim"
		l.blocker.PlatformVerification = &evidence
		l.blocker.ConfigurationVersion = "isolated-competing-start"
		l.blocker.InvocationID = aicapability.PlatformVerificationInvocationID(evidence.Reference, l.blocker.ConfigurationVersion, fact.PromptVersion, 1)
		l.blocker.InputHash = strings.Repeat("a", 64)
		l.blocker.Outcome = aicapability.InvocationDispatched
		l.blocker.FinishedAt = time.Time{}
		l.blocker.UsageKnown = false
		l.blocker.BillableUsage = nil
		l.blocker.PromptTokens, l.blocker.CompletionTokens, l.blocker.TotalTokens = 0, 0, 0
		l.blocker.ProviderRequestID = ""
		claimed, err := l.replica.ClaimSharedPlatformDispatch(ctx, l.blocker, l.policy, func(context.Context) (aicapability.SharedPlatformSendPolicy, error) { return l.policy, nil })
		if err != nil {
			return err
		}
		if !claimed {
			return d.ErrConflict
		}
	}
	return nil
}

func TestBailianVerificationResumesCappedThroughSharedPostgres(t *testing.T) {
	for _, test := range []struct {
		name   string
		output int
		status string
	}{
		{"expected output limit", 32, "verified"},
		{"trusted output overrun", 60, "not-verified"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testBailianVerificationResumesCapped(t, test.output, test.status)
		})
	}
}

func testBailianVerificationResumesCapped(t *testing.T, output int, status string) {
	f := newPrepareFixture(t, "run")
	ctx := t.Context()
	_, err := PrepareRun(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareInvocationDirectSettlement(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(`ALTER TABLE public.ai_invocations
		DROP CONSTRAINT ai_invocations_billing_mode_check,
		ADD CONSTRAINT ai_invocations_billing_mode_check CHECK (billing_mode IN ('platform_points','usage_only','platform_verification'))`).Error)
	require.NoError(t, routestore.InstallSchema(ctx, f.db))
	require.NoError(t, f.db.Exec(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='model_route_config_writer')
		THEN CREATE ROLE model_route_config_writer LOGIN PASSWORD 'synthetic-native-role' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; END IF; END $$`).Error)
	require.NoError(t, f.db.Exec("GRANT CONNECT ON DATABASE "+f.name+" TO model_route_config_writer").Error)
	require.NoError(t, f.db.Exec(`GRANT USAGE ON SCHEMA public TO model_route_config_writer;
		GRANT SELECT,INSERT ON public.ai_route_config_revisions TO model_route_config_writer;
		GRANT SELECT,INSERT,UPDATE ON public.ai_route_config_current TO model_route_config_writer;`).Error)
	writerDB := f.role(t, "model_route_config_writer")
	require.Error(t, writerDB.Exec("SELECT invocation_id FROM public.ai_invocations LIMIT 1").Error)
	routes, err := routestore.New(writerDB)
	require.NoError(t, err)
	runtime := f.role(t, "product_agent_runtime")
	require.Error(t, runtime.Exec("SELECT revision_id FROM public.ai_route_config_revisions LIMIT 1").Error)
	primary, err := aistore.NewStartupInvocationRecorder(ctx, runtime)
	require.NoError(t, err)
	replica, err := aistore.NewStartupInvocationRecorder(ctx, f.role(t, "product_agent_runtime"))
	require.NoError(t, err)
	primary.SetUsageSettler(unexpectedProbeSettlement{t})

	connection := aicapability.ScopedCommandID("uc-", "probe-fixture", "platform", "administrator", "managed")
	meta := credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: credential.BailianResponsesProvider,
		Channel: credential.BailianResponsesChannel, Region: credential.BailianResponsesRegion, Revision: 1, Enabled: true, KeyPresent: true,
		BaseURL: "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"}.WithIdentity()
	managed := managedVerificationFixture{meta}
	now := time.Now().UTC()
	price, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{{
		ID: "reference-price", PlatformConnectionID: connection, Provider: "qwen", Region: meta.Region, Channel: meta.Channel,
		Model: credential.BailianResponsesModel, Currency: "CNY", ServiceType: "standard-sync", UsageVersion: aicapability.ReferenceTextTotalsV1,
		Rates: aicapability.OfficialModelRates{InputText: 10_000_000, OutputText: 30_000_000}, SourceURL: "https://help.aliyun.com/zh/model-studio/qwen4-max",
		VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour),
	}}}, "probe-tariff", nil, now)
	require.NoError(t, err)
	channel := d.PlatformChannel{ConnectionID: connection}
	require.NoError(t, channel.SetTextModel(d.PlatformTextModelInput{PriceID: "reference-price", Model: credential.BailianResponsesModel}, "draft"))
	for _, config := range []struct {
		scope   d.Scope
		payload d.Payload
	}{
		{d.PlatformPricesScope(), d.Payload{PlatformPrices: &price}},
		{d.PlatformChannelScope(connection), d.Payload{PlatformChannel: &channel}},
	} {
		_, err := routes.Publish(ctx, d.Command{Scope: config.scope, ActorID: "admin", Key: "fixture", Fingerprint: "fixture",
			Input: d.Input{ExpectedRevision: d.NoRevision}}, func(d.CredentialReader, string) (d.Payload, error) { return config.payload, nil })
		require.NoError(t, err)
	}

	policy := aicapability.SharedPlatformSendPolicy{Account: "same-fixture-payer", Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1}
	ledger := &contendedVerificationLedger{GormInvocationRecorder: primary, replica: replica, policy: policy}
	var sends atomic.Int32
	service := qualified.PlatformChannels{
		Reader: routes, Writer: routes, VerificationSecrets: managed, BailianResponsesRegistration: true,
		Catalog: &qualified.SharedCatalog{Managed: &qualified.ManagedDefinitions{Metadata: managed, Registrations: managed}, Prices: &d.PlatformPricesService{Repository: routes}},
		SharedBailianVerification: &qualified.SharedBailianVerification{
			Ledger: ledger,
			ResolvePolicy: func(context.Context, string, string) (aicapability.SharedPlatformSendPolicy, error) {
				return policy, nil
			},
			Transport: storedVerificationTransport(func(req *http.Request) (*http.Response, error) {
				sends.Add(1)
				wire, e := io.ReadAll(req.Body)
				if e != nil {
					return nil, e
				}
				body := `{"id":"normal-response","model":"qwen4-max","store":false,"background":false,"service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"SHUOMI-OK"}]}],"usage":{"input_tokens":77,"output_tokens":4,"total_tokens":81}}`
				if strings.Contains(string(wire), `"max_output_tokens":32`) {
					body = fmt.Sprintf(`{"id":"capped-response","model":"qwen4-max","store":false,"background":false,"service_tier":"default","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[],"usage":{"input_tokens":77,"output_tokens":%d,"total_tokens":%d}}`, output, 77+output)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}),
		},
	}
	auth := func(context.Context) bool { return true }
	member := qualified.WithBailianVerificationMember(ctx, "platform", "first-admin-grant")
	got, err := service.VerifyBailian(member, connection, "first-admin", 1, false, qualified.BailianVerificationIntent{Action: "start"}, auth)
	require.NoError(t, err)
	require.Equal(t, "capped", got.Continuation)
	require.EqualValues(t, 1, sends.Load())
	require.EqualValues(t, 890, got.Normal.ReferenceCostMicros)

	scope := d.BailianVerificationScope(connection, meta.Reference)
	origin, err := routes.Receipt(ctx, scope, "start")
	require.NoError(t, err)
	blocked, err := routes.Current(ctx, scope)
	require.NoError(t, err)
	cappedID := aicapability.PlatformVerificationInvocationID(scope.Capability, origin.ID, d.BailianStandardProbeVersion, 2)
	found, err := replica.HasInvocationID(ctx, cappedID)
	require.NoError(t, err)
	require.False(t, found)
	view, err := service.BailianVerification(ctx, connection, false)
	require.NoError(t, err)
	require.Equal(t, "capped", view.Continuation)
	still, err := routes.Current(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, blocked.ID, still.ID)

	ledger.blocker.Outcome = aicapability.InvocationFailed
	ledger.blocker.ErrorCode = "rejected_before_dispatch"
	ledger.blocker.FinishedAt = time.Now().UTC()
	require.NoError(t, replica.RecordInvocation(ctx, ledger.blocker))
	second := qualified.WithBailianVerificationMember(ctx, "platform", "second-admin-grant")
	otherRoutes, err := routestore.New(f.role(t, "model_route_config_writer"))
	require.NoError(t, err)
	replicaService := service
	replicaService.Reader, replicaService.Writer = otherRoutes, otherRoutes
	replicaDispatch := *service.SharedBailianVerification
	replicaDispatch.Ledger = replica
	replicaService.SharedBailianVerification = &replicaDispatch
	resume := qualified.BailianVerificationIntent{Action: "continue-capped", Revision: view.VerificationRevision}
	require.Equal(t, blocked.ID, resume.Revision)
	release, results := make(chan struct{}), make(chan error, 2)
	go func() {
		<-release
		_, err := service.VerifyBailian(member, connection, "first-admin", 1, false, resume, auth)
		results <- err
	}()
	go func() {
		<-release
		_, err := replicaService.VerifyBailian(second, connection, "second-admin", 1, false, resume, auth)
		results <- err
	}()
	close(release)
	require.NoError(t, <-results)
	require.NoError(t, <-results)
	got, err = service.BailianVerification(ctx, connection, false)
	require.NoError(t, err)
	require.Equal(t, status, got.Status)
	require.EqualValues(t, 2, sends.Load())
	require.EqualValues(t, output, got.Capped.OutputTokens)
	require.EqualValues(t, 770+output*30, got.Capped.ReferenceCostMicros)
	found, err = replica.HasInvocationID(ctx, cappedID)
	require.NoError(t, err)
	require.True(t, found)
	cappedClaim, err := routes.Receipt(ctx, scope, "claim-"+blocked.ID)
	require.NoError(t, err)
	lease := cappedClaim.Payload.BailianVerification.SharedAttempt.Pending
	actual, found, err := replica.FindPlatformVerificationInvocation(ctx, lease.Organization, lease.Member, cappedID, lease.WireHash)
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, actual.UsageKnown)
	require.Equal(t, output, actual.CompletionTokens)
	require.Equal(t, status == "verified", actual.PlatformVerification.Passed)
	var observedAt time.Time
	require.NoError(t, f.db.Raw("SELECT shared_usage_observed_at FROM public.ai_invocations WHERE invocation_id = ?", cappedID).Scan(&observedAt).Error)
	require.False(t, observedAt.IsZero())
	if output > 32 {
		fullUsage := *actual.BillableUsage
		fullUsage.InputText += 77
		fullUsage.OutputText += 4
		cost, err := actual.OfficialTariff.SettlementMicropoints(fullUsage)
		require.NoError(t, err)
		atObservedLimit := policy
		atObservedLimit.ActualLimitMicropoints = cost
		next := actual
		evidence := *actual.PlatformVerification
		evidence.Sent, evidence.Passed = false, false
		next.PlatformVerification = &evidence
		next.ConfigurationVersion = "after-overrun"
		next.InvocationID = aicapability.PlatformVerificationInvocationID(evidence.Reference, next.ConfigurationVersion, next.PromptVersion, next.Attempt)
		next.InputHash = strings.Repeat("f", 64)
		next.Outcome, next.FinishedAt = aicapability.InvocationDispatched, time.Time{}
		next.UsageKnown, next.BillableUsage = false, nil
		next.PromptTokens, next.CompletionTokens, next.TotalTokens, next.ProviderRequestID = 0, 0, 0, ""
		claimed, err := replica.ClaimSharedPlatformDispatch(ctx, next, atObservedLimit,
			func(context.Context) (aicapability.SharedPlatformSendPolicy, error) { return atObservedLimit, nil })
		require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
		require.False(t, claimed)
	}
	_, err = service.VerifyBailian(second, connection, "second-admin", 1, false, resume, auth)
	require.NoError(t, err)
	require.EqualValues(t, 2, sends.Load())
}
