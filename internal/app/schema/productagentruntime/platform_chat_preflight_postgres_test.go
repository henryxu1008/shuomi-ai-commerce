package productagentruntime

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/currentapplication"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPlatformChatPreflightRecognizesActualRuntimeRole(t *testing.T) {
	f := newPrepareFixture(t, "run")
	ctx := t.Context()
	_, err := PrepareRun(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareInvocationDirectSettlement(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.NoError(t, err)
	require.NoError(t, routestore.InstallSchema(ctx, f.db))
	require.NoError(t, f.db.Exec(`GRANT SELECT ON public.ai_route_config_current TO product_agent_runtime`).Error)
	runtime := f.role(t, "product_agent_runtime")
	var user string
	require.NoError(t, runtime.Raw("SELECT session_user").Scan(&user).Error)
	require.Equal(t, "product_agent_runtime", user)
	check := func(billing, busy, fence bool) {
		require.NoError(t, runtime.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			v := aistore.InspectPlatformChatLedger(ctx, tx)
			require.True(t, v.PrimaryVisible)
			require.True(t, v.SharedSchema)
			require.Equal(t, billing, v.VerificationBillingMode)
			require.True(t, v.RuntimeLedgerPrivileges)
			require.Equal(t, fence, v.PriceHeadFencePrepared)
			queue := "locally_clear"
			if busy {
				queue = "pending_or_overrun"
			}
			require.Equal(t, queue, aistore.InspectRecordedPlatformChatQueue(ctx, tx, aicapability.OpenAITextProbeAccount))
			return nil
		}, &sql.TxOptions{ReadOnly: true}))
	}
	check(false, false, false)
	// The actual restricted role, not a table owner, hits the missing
	// price lock authority before any provider can be called.
	require.ErrorContains(t, runtime.Exec("SELECT revision_id FROM public.ai_route_config_current WHERE false FOR SHARE").Error, "permission denied")
	require.ErrorContains(t, runtime.Exec("SELECT secret_ciphertext FROM public.ai_channel_connections WHERE false").Error, "permission denied")
	owner := aistore.InspectPlatformChatLedger(ctx, f.db)
	require.False(t, owner.RuntimeLedgerPrivileges, "owner tests cannot prove runtime grants")
	require.False(t, owner.PriceHeadFencePrepared, "owner tests cannot prove runtime lock grants")
	r := aistore.NewGormInvocationRecorder(runtime)
	ok, err := r.ClaimInvocation(ctx, aicapability.InvocationRecord{InvocationID: "synthetic-queue", TenantID: "lab", UserID: "actor", MemberID: "member", AgentRunID: "synthetic-run", InputHash: "input",
		StartedAt: time.Now().UTC(), Outcome: aicapability.InvocationDispatched, Operation: aicapability.OperationProductContentDecision})
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, f.db.Exec("UPDATE public.ai_invocations SET shared_dispatch_account=?,billing_mode='platform_points' WHERE invocation_id='synthetic-queue'", aicapability.OpenAITextProbeAccount).Error)
	other := aicapability.InvocationRecord{InvocationID: "synthetic-usage-only", TenantID: "lab", UserID: "actor", MemberID: "member", AgentRunID: "synthetic-run", InputHash: "input",
		StartedAt: time.Now().UTC(), Outcome: aicapability.InvocationDispatched, Operation: aicapability.OperationProductContentDecision}
	claimed, err := r.ClaimInvocation(ctx, other)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, f.db.Exec("UPDATE public.ai_invocations SET billing_mode='usage_only' WHERE invocation_id='synthetic-usage-only'").Error)
	snapshot := func() string {
		var v string
		require.NoError(t, f.db.Raw("SELECT jsonb_agg(to_jsonb(i) ORDER BY invocation_id)::text FROM public.ai_invocations i").Scan(&v).Error)
		return v
	}
	before := snapshot()
	check(false, true, false)
	result, err := PrepareInvocationPlatformVerification(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "CREATED", result.Outcome)
	result, err = PrepareInvocationPlatformVerification(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "ALREADY_READY", result.Outcome)
	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareInvocationDirectSettlement(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareInvocationBillingMode(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareProviderRejectionProof(ctx, f.db)
	require.NoError(t, err)
	check(true, true, false)
	require.Equal(t, before, snapshot(), "old charges and unresolved receipts must not be rewritten")
	testPreflightTargets(t, f, runtime)
	require.Error(t, aistore.VerifyPlatformVerificationPriceFence(ctx, runtime))
	require.NoError(t, f.db.Exec(`ALTER TABLE public.ai_route_config_current OWNER TO product_agent_owner;
		ALTER TABLE public.ai_route_config_revisions OWNER TO product_agent_owner`).Error)
	result, err = PreparePlatformVerificationPriceFence(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "CREATED", result.Outcome)
	result, err = PreparePlatformVerificationPriceFence(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "ALREADY_READY", result.Outcome)
	check(true, true, true)
	require.ErrorContains(t, runtime.Exec("UPDATE public.ai_route_config_current SET revision_id='' WHERE false").Error, "permission denied")
	require.ErrorContains(t, runtime.Exec("SELECT revision_id FROM public.ai_route_config_current WHERE false FOR SHARE").Error, "permission denied")
	testPriceOwnerFencing(t, f, runtime)
	require.NoError(t, f.db.Exec("GRANT UPDATE(payload) ON public.ai_route_config_revisions TO model_route_config_writer").Error)
	require.Error(t, aistore.VerifyPlatformVerificationPriceFence(ctx, runtime), "immutable priced snapshot cannot be editable behind its locked head")
	require.NoError(t, f.db.Exec("REVOKE UPDATE(payload) ON public.ai_route_config_revisions FROM model_route_config_writer").Error)
	require.NoError(t, aistore.VerifyPlatformVerificationPriceFence(ctx, runtime))
	require.NoError(t, f.db.Exec("ALTER ROLE product_agent_owner LOGIN").Error)
	require.Error(t, aistore.VerifyPlatformVerificationPriceFence(ctx, runtime), "a login definer is not the approved owner")
	require.NoError(t, f.db.Exec("ALTER ROLE product_agent_owner NOLOGIN").Error)
	require.NoError(t, f.db.Exec("GRANT EXECUTE ON FUNCTION public.lock_platform_verification_price_head_v1() TO PUBLIC").Error)
	require.Error(t, aistore.VerifyPlatformVerificationPriceFence(ctx, runtime))
	_, err = PreparePlatformVerificationPriceFence(ctx, f.db)
	require.Error(t, err, "drifted ACL must not be silently repaired")
	require.Equal(t, before, snapshot())
	require.NoError(t, f.db.Exec(`ALTER TABLE public.ai_invocations DROP CONSTRAINT ai_invocations_billing_mode_check,
		ADD CONSTRAINT ai_invocations_billing_mode_check CHECK (billing_mode IN ('platform_points','usage_only','unrecognized'))`).Error)
	_, err = PrepareInvocationPlatformVerification(ctx, f.db)
	require.ErrorContains(t, err, "unrecognized original invocation billing constraint")
	require.Equal(t, before, snapshot())
}

func testPreflightTargets(t *testing.T, f prepareFixture, runtime *gorm.DB) {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, f.db.Exec(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='model_route_config_writer')
		THEN CREATE ROLE model_route_config_writer LOGIN PASSWORD 'synthetic-native-role' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; END IF; END $$`).Error)
	require.NoError(t, f.db.Exec("GRANT CONNECT ON DATABASE "+f.name+" TO model_route_config_writer").Error)
	require.NoError(t, f.db.Exec(`GRANT USAGE ON SCHEMA public TO model_route_config_writer;
		GRANT SELECT ON public.ai_route_config_revisions TO product_agent_runtime;
		GRANT SELECT,INSERT ON public.ai_route_config_revisions TO model_route_config_writer;
		GRANT SELECT,INSERT,UPDATE ON public.ai_route_config_current TO model_route_config_writer;
		GRANT SELECT ON public.ai_channel_credential_bindings TO model_route_config_writer`).Error)
	_, err := PrepareManagedModelChannels(ctx, f.db)
	require.NoError(t, err)
	_, err = PreparePlatformBailianText(ctx, f.db)
	require.NoError(t, err)

	key := "synthetic-provider-key-do-not-output"
	protection, err := channelstore.NewProtection("fixture-protector", bytes.Repeat([]byte{1}, 32))
	require.NoError(t, err)
	writer, err := channelstore.New(f.role(t, "title_credential_writer"), protection)
	require.NoError(t, err)
	priceOwner, err := routestore.New(f.role(t, "model_route_config_writer"))
	require.NoError(t, err)
	var selections []currentapplication.PlatformChatPreflightTarget
	var lines []d.PublishedModelPrice
	now := time.Now().UTC()
	for _, p := range []struct {
		name, provider, template, endpoint, channel, region, currency, service, url string
		registered                                                                  bool
	}{
		{"fixture-openai", "openai", credential.OfficialMiniTemplate, "", credential.OfficialOpenAIChannel, "global", "USD", "standard-sync", "https://developers.openai.com/api/docs/pricing", true},
		{"fixture-qwen", "qwen", credential.BailianResponsesTemplate, "https://preflight-test.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", aicapability.BailianPlainChatVerificationPriceChannel, credential.BailianResponsesRegion, "CNY", "ordinary-chat-verification", "https://help.aliyun.com/zh/model-studio/model-pricing", false},
	} {
		cmd, e := credential.NewRegistrationCommand(credential.PlatformOwner, "fixture-admin", p.name, credential.RegistrationInput{
			Template: p.template, Name: p.name, APIKey: key, BaseURL: p.endpoint})
		require.NoError(t, e)
		saved, e := writer.CreateRegistration(ctx, cmd)
		require.NoError(t, e)
		connection := saved.Connection.ConnectionID
		selections = append(selections, currentapplication.PlatformChatPreflightTarget{Connection: connection, Model: p.name})
		line := d.PublishedModelPrice{ID: "price-" + p.name, PlatformConnectionID: connection, Provider: p.provider, Region: p.region,
			ServiceType: p.service, Model: p.name, Channel: p.channel, Currency: p.currency, UsageVersion: aicapability.ReferenceTextTotalsV1,
			Rates: aicapability.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000}, SourceURL: p.url, VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
		lines = append(lines, line)
		scope := d.PlatformChannelScope(connection)
		body := d.Payload{PlatformChannel: &d.PlatformChannel{ConnectionID: connection}}
		if p.registered {
			scope = d.PlatformRegisteredTextScope(connection)
			body.PlatformRegisteredTextCredentialRevision = saved.Connection.Revision
		}
		_, e = priceOwner.Publish(ctx, d.Command{Scope: scope, ActorID: "admin", Key: "fixture", Fingerprint: "fixture",
			Input: d.Input{ExpectedRevision: d.NoRevision}}, func(_ d.CredentialReader, revision string) (d.Payload, error) {
			return body, body.PlatformChannel.SetTextModel(d.PlatformTextModelInput{Model: p.name, PriceID: line.ID, Organizations: []string{}}, revision)
		})
		require.NoError(t, e)
	}
	// No price-control change should occur when someone runs the inspector.
	prices := &d.PlatformPricesService{Repository: priceOwner}
	published, err := prices.Publish(ctx, "admin", "fixture-price", d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: lines})
	require.NoError(t, err)
	role := func(user string) currentapplication.DatabaseConfig {
		return currentapplication.DatabaseConfig{Host: "127.0.0.1", Port: 1234, User: user, Database: f.name, MaxConnections: 1}
	}
	priceDB, management := role("model_route_config_writer"), role("title_credential_writer")
	cfg := &currentapplication.Config{ProductAgent: &currentapplication.ProductAgentConfig{Database: role("product_agent_runtime")},
		ModelRoutePricing: &currentapplication.ModelRoutePricingConfig{Writer: &priceDB, PlatformMaintainerOrganization: "fixture-org"},
		ChannelCredentials: &currentapplication.ChannelCredentialsConfig{Reader: role("ai_channel_secret_reader"), ManagementWriter: &management,
			ProtectionKeyID: "fixture-key", ProtectionKey: "not-used-by-inspection"}}
	cfg.Identity.ProjectID = "fixture-project"
	secretRole := f.role(t, "ai_channel_secret_reader")
	called := []string{}
	report := currentapplication.InspectPlatformChatVerification(ctx, cfg, selections[0], selections[1], func(_ context.Context, db currentapplication.DatabaseConfig) (*gorm.DB, func(), error) {
		called = append(called, db.User)
		switch db.User {
		case "product_agent_runtime":
			return runtime, nil, nil
		case "ai_channel_secret_reader":
			return secretRole, nil, nil
		default:
			t.Fatal("inspection opened an unauthorized role")
			return nil, nil, nil
		}
	})
	require.Equal(t, []string{"product_agent_runtime", "ai_channel_secret_reader"}, called)
	require.Equal(t, "blocked", report.Status)
	require.False(t, report.DispatchEnabled)
	require.Contains(t, report.Missing, "prepared_price_head_fence")
	require.Contains(t, report.Missing, "provider_payer_mapping")
	require.NotContains(t, report.Missing, "existing_bounded_secret_role_privileges")
	require.Len(t, report.Targets, 2)
	for _, target := range report.Targets {
		require.Equal(t, "registered", target.Registration)
		require.True(t, target.StoredKey)
		require.Equal(t, "published", target.ReferencePrice)
	}
	require.Equal(t, "USD", report.Targets[0].Currency)
	require.Equal(t, "pending_or_overrun", report.Targets[0].LocalQueue)
	require.Equal(t, "CNY", report.Targets[1].Currency)
	require.Equal(t, "payer_mapping_required", report.Targets[1].LocalQueue)
	data, err := json.Marshal(report)
	require.NoError(t, err)
	require.NotContains(t, string(data), key)
	require.NotContains(t, string(data), "not-used-by-inspection")
	require.NotContains(t, string(data), "preflight-test.cn-beijing")
	t.Logf("Synthetic preflight: %s", data)
	after, err := prices.Current(ctx)
	require.NoError(t, err)
	require.Equal(t, published.ID, after.ID)
	var count int64
	require.NoError(t, runtime.Table("public.ai_invocations").Count(&count).Error)
	require.EqualValues(t, 2, count, "only the original history was recorded")
}

func testPriceOwnerFencing(t *testing.T, f prepareFixture, runtime *gorm.DB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	writer, err := routestore.New(f.role(t, "model_route_config_writer"))
	require.NoError(t, err)
	svc := &d.PlatformPricesService{Repository: writer}
	prior, err := svc.Current(ctx)
	require.NoError(t, err)
	lines := append([]d.PublishedModelPrice(nil), prior.Payload.PlatformPrices.Prices...)
	for i := range lines {
		lines[i].Version = ""
	}
	call := func(tx *gorm.DB) (string, error) {
		var captured string
		err := tx.Raw("SELECT COALESCE(public.lock_platform_verification_price_head_v1(),'')").Scan(&captured).Error
		return captured, err
	}
	waiting := func(user string) bool {
		var wait bool
		err := f.db.WithContext(ctx).Raw("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND usename=? AND wait_event_type='Lock')", user).Scan(&wait).Error
		return err == nil && wait
	}
	type publication struct {
		r   d.Revision
		err error
	}
	// Reader wins first: BOTH manual re-publish (old price payload, new head)
	// and the official FX deadline path queue behind the same current row.
	for _, action := range []string{"manual-old-value-republish", "automatic-fx"} {
		lock := runtime.WithContext(ctx).Begin()
		require.NoError(t, lock.Error)
		defer lock.Rollback()
		captured, e := call(lock)
		require.NoError(t, e)
		require.Equal(t, prior.ID, captured)
		saved := make(chan publication, 1)
		in := d.PlatformPricesInput{ExpectedRevision: prior.ID, Prices: lines}
		go func(action string, input d.PlatformPricesInput) {
			var r d.Revision
			var err error
			if action == "automatic-fx" {
				now := time.Now().UTC()
				input.FX = []d.PublishedFXRate{{Currency: "USD", RateDate: now.Format("2006-01-02"), CNYMicrosPerCurrencyUnit: 7_123_456,
					SourceURL: "https://www.chinamoney.com.cn/chinese/bkccpr/", VerifiedAt: now, EffectiveFrom: now.Add(-time.Second), EffectiveUntil: now.Add(time.Hour)}}
				r, err = svc.PublishBefore(ctx, "platform-fx", "verify-fence-fx", input, now.Add(time.Minute))
			} else {
				r, err = svc.Publish(ctx, "platform-admin", "verify-fence-republish", input)
			}
			saved <- publication{r, err}
		}(action, in)
		require.Eventually(t, func() bool { return waiting("model_route_config_writer") }, 2*time.Second, 10*time.Millisecond, action)
		require.NoError(t, lock.Commit().Error)
		got := <-saved
		require.NoError(t, got.err)
		require.NotEqual(t, prior.ID, got.r.ID)
		require.Equal(t, prior.ID, got.r.Parent)
		prior = got.r
	}
	// Writer wins first: original Store.Publish holds its FOR UPDATE while
	// authorizing. A later contender must read the new ID, not its old
	// start-of-statement snapshot. This is the case a plain SELECT misses.
	publish := func(head, key string, authorize func(context.Context) error) (d.Revision, error) {
		return writer.Publish(ctx, d.Command{
			Scope: d.PlatformPricesScope(), ActorID: "platform-admin", Key: key, Fingerprint: key,
			Input: d.Input{ExpectedRevision: head}, AuthorizeWrite: authorize,
		}, func(_ d.CredentialReader, _ string) (d.Payload, error) {
			return d.Payload{PlatformPrices: prior.Payload.PlatformPrices}, nil
		})
	}
	locked := make(chan struct{})
	proceed := make(chan struct{})
	written := make(chan publication, 1)
	// Only the lock notification is one-shot. The store checks authorization
	// after taking the row lock and again immediately before commit.
	notifyLocked := sync.OnceFunc(func() { close(locked) })
	go func() {
		r, e := publish(prior.ID, "verify-fence-writer-first", func(ctx context.Context) error {
			notifyLocked()
			select {
			case <-proceed:
			case <-ctx.Done():
			}
			return ctx.Err()
		})
		written <- publication{r, e}
	}()
	select {
	case <-locked:
	case early := <-written:
		require.FailNow(t, "writer never reached row fence", "%v", early.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	type observation struct {
		value string
		err   error
	}
	seen := make(chan observation, 1)
	go func() {
		var captured string
		e := runtime.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var err error
			captured, err = call(tx)
			return err
		}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		seen <- observation{captured, e}
	}()
	require.Eventually(t, func() bool { return waiting("product_agent_runtime") }, 2*time.Second, 10*time.Millisecond)
	close(proceed)
	r := <-written
	require.NoError(t, r.err)
	o := <-seen
	require.NoError(t, o.err)
	require.NotEqual(t, prior.ID, o.value)
	require.Equal(t, r.r.ID, o.value)

	// Losing authorization after the lock check must roll back both the
	// price head and the receipt, even with an otherwise valid publication.
	const key = "verify-fence-revoked"
	revoked := errors.New("price publication permission revoked")
	checks := 0
	_, err = publish(r.r.ID, key, func(context.Context) error {
		checks++
		if checks == 1 {
			return nil
		}
		return revoked
	})
	require.ErrorIs(t, err, revoked)
	current, err := svc.Current(ctx)
	require.NoError(t, err)
	require.Equal(t, r.r.ID, current.ID)
	_, err = writer.Receipt(ctx, d.PlatformPricesScope(), key)
	require.ErrorIs(t, err, d.ErrNotFound)
}
