package currentapplication

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"

	"github.com/google/uuid"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/productagentruntime"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Exercise actual independent owner roles and the ordinary production model
// configuration constructor; never configure a provider or send a request.
func TestFreshLocalModelOwnersWithPostgres(t *testing.T) {
	dsn := os.Getenv("ISSUE688_RUNTIME_TEST_DSN")
	if dsn == "" {
		t.Skip("requires the existing task-owned native installer PostgreSQL fixture")
	}
	require.Contains(t, dsn, "host=127.0.0.1")
	require.Contains(t, dsn, "user=issue398_owner")
	require.Contains(t, dsn, "dbname=issue688_tests")
	ctx := context.Background()
	open := func(extra string) *gorm.DB {
		t.Helper()
		db, err := gorm.Open(postgres.Open(dsn+extra), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	admin := open("")
	rolePassword := func(role string) string {
		switch role {
		case "model_route_config_writer":
			return strings.Repeat("a", 48)
		case "title_credential_writer":
			return strings.Repeat("b", 48)
		case "ai_channel_secret_reader":
			return strings.Repeat("c", 48)
		default:
			return "synthetic-native-role"
		}
	}
	for _, role := range []string{"product_agent_owner", "product_agent_runtime", "title_credential_writer", "ai_channel_secret_reader", "model_route_config_writer", "account_audit_product_reader"} {
		// This is a task-owned cluster. Existing roles are never modified.
		var exists bool
		require.NoError(t, admin.Raw("SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=?)", role).Scan(&exists).Error)
		if !exists {
			require.NoError(t, admin.Exec(`CREATE ROLE `+role+` LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 2 PASSWORD '`+rolePassword(role)+`'`).Error)
			t.Cleanup(func() { require.NoError(t, admin.Exec("DROP ROLE "+role).Error) })
		}
	}
	name := "issue688_fresh_models_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, admin.Exec("CREATE DATABASE "+name+" OWNER product_agent_owner").Error)
	t.Cleanup(func() { require.NoError(t, admin.Exec("DROP DATABASE "+name+" WITH (FORCE)").Error) })
	require.NoError(t, admin.Exec("REVOKE ALL ON DATABASE "+name+" FROM PUBLIC").Error)
	require.NoError(t, admin.Exec("GRANT CONNECT ON DATABASE "+name+" TO product_agent_runtime,title_credential_writer,ai_channel_secret_reader,model_route_config_writer,account_audit_product_reader").Error)
	owner := open(" dbname=" + name)
	require.NoError(t, owner.Exec("REVOKE CREATE ON SCHEMA public FROM PUBLIC").Error)
	require.NoError(t, owner.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		if err := aistore.AutoMigrateInvocationLedger(tx); err != nil {
			return err
		}
		return tx.Exec("GRANT USAGE ON SCHEMA public TO account_audit_product_reader; GRANT SELECT ON public.ai_invocations TO product_agent_runtime,account_audit_product_reader").Error
	}))
	_, err := productagentruntime.PrepareRun(ctx, owner)
	require.NoError(t, err)
	reader := open(" dbname=" + name + " user=product_agent_runtime password=synthetic-native-role")
	original, err := aistore.NewStartupInvocationRecorder(ctx, reader)
	require.NoError(t, err)
	require.False(t, original.SharedPlatformDispatchPrepared(ctx))
	for _, prepare := range []func(context.Context, *gorm.DB) (productagentruntime.Result, error){
		productagentruntime.PrepareInvocationBillingMode,
		productagentruntime.PrepareInvocationDirectSettlement,
		productagentruntime.PrepareInvocationSharedDispatch,
	} {
		_, err = prepare(ctx, owner)
		require.NoError(t, err)
	}
	sharedOnly, err := aistore.NewStartupInvocationRecorder(ctx, reader)
	require.NoError(t, err)
	require.True(t, sharedOnly.SharedPlatformDispatchPrepared(ctx))
	constraint, err := aistore.ReadInvocationBillingConstraint(ctx, reader)
	require.NoError(t, err)
	require.Equal(t, aistore.InvocationBillingModeCheck, constraint, "shared dispatch alone cannot claim a model test")
	_, err = productagentruntime.PrepareInvocationPlatformVerification(ctx, owner)
	require.NoError(t, err)
	require.NoError(t, productagentruntime.VerifyInvocationRecoveryRuntime(ctx, reader))
	ledger, err := aistore.NewStartupInvocationRecorder(ctx, reader)
	require.NoError(t, err)
	require.True(t, ledger.SharedPlatformDispatchPrepared(ctx))
	constraint, err = aistore.ReadInvocationBillingConstraint(ctx, reader)
	require.NoError(t, err)
	require.Equal(t, aistore.InvocationPlatformVerificationBillingModeCheck, constraint)
	require.NoError(t, owner.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		if err := routestore.InstallSchema(ctx, tx); err != nil {
			return err
		}
		return tx.Exec(routestore.GrantSQL("product_agent_runtime", false) + routestore.GrantSQL("model_route_config_writer", true)).Error
	}))
	_, err = productagentruntime.PrepareManagedModelChannels(ctx, owner)
	require.NoError(t, err)
	_, err = productagentruntime.PreparePlatformOpenAIText(ctx, owner)
	require.NoError(t, err)
	_, err = productagentruntime.PreparePlatformTextSetupRegistration(ctx, owner)
	require.NoError(t, err)
	pg, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	configDB := func(role string, max int) DatabaseConfig {
		return DatabaseConfig{Host: pg.Host, Port: int(pg.Port), Database: name, User: role, MaxConnections: max}
	}
	cfg := &Config{NativeModelOwnerCredentials: true, Identity: IdentityConfig{ProjectID: "local-bootstrap-project"}, ProductAgent: &ProductAgentConfig{Database: configDB("product_agent_runtime", 4)},
		ModelRoutePricing:  &ModelRoutePricingConfig{Writer: ptrLocalBusinessDB(configDB("model_route_config_writer", 2)), PlatformMaintainerOrganization: "local-bootstrap-org", PlatformTextSetupTemplates: providerpreset.PlatformTextSetupTemplates(), OwnedCommerceActionTests: true},
		ChannelCredentials: &ChannelCredentialsConfig{Reader: configDB("ai_channel_secret_reader", 2), ManagementWriter: ptrLocalBusinessDB(configDB("title_credential_writer", 2)), ProtectionKeyID: "local-channel-v1"}}
	require.NoError(t, cfg.loadNativeModelOwnerCredentials(nativeModelOwnerFixtureWithReader(t, true)))
	writer := open(" dbname=" + name + " user=" + cfg.ModelRoutePricing.Writer.User + " password=" + cfg.ModelRoutePricing.Writer.Password)
	credentialWriter := open(" dbname=" + name + " user=" + cfg.ChannelCredentials.ManagementWriter.User + " password=" + cfg.ChannelCredentials.ManagementWriter.Password)
	secretReader, secretsDB, err := openChannelCredentials(ctx, cfg, func(_ context.Context, c DatabaseConfig) (*gorm.DB, error) {
		return open(" dbname=" + c.Database + " user=" + c.User + " password=" + c.Password), nil
	})
	require.NoError(t, err)
	require.NotNil(t, secretReader)
	require.NotNil(t, secretsDB)
	require.False(t, cfg.needsChannelSecrets())
	require.NoError(t, channelstore.VerifySecretReader(ctx, secretsDB))
	require.NoError(t, owner.Exec("REVOKE SELECT ON public.ai_channel_connections FROM ai_channel_secret_reader").Error)
	require.Error(t, channelstore.VerifySecretReader(ctx, secretsDB))
	require.NoError(t, owner.Exec("GRANT SELECT ON public.ai_channel_connections TO ai_channel_secret_reader").Error)
	require.NoError(t, channelstore.VerifySecretReader(ctx, secretsDB))
	require.Error(t, channelstore.VerifySecretReader(ctx, reader))
	require.Error(t, channelstore.VerifySecretReader(ctx, credentialWriter))
	require.Error(t, reader.Exec("SELECT secret_ciphertext FROM public.ai_channel_connections WHERE false").Error)
	for _, sql := range []string{
		"SELECT * FROM public.ai_invocations WHERE false",
		"SELECT * FROM public.ai_channel_connection_receipts WHERE false",
		"UPDATE public.ai_channel_connections SET enabled=false WHERE false",
		"DELETE FROM public.ai_channel_connections WHERE false",
	} {
		require.Error(t, secretsDB.Exec(sql).Error)
	}
	catalog, err := qualified.NewCatalog(nil)
	require.NoError(t, err)
	read, manage, _, err := prepareSharedModelServices(ctx, reader, writer, catalog)
	require.NoError(t, err)
	manager, err := prepareChannelManagement(ctx, cfg, reader, credentialWriter, nil, manage.Catalog.(*qualified.SharedCatalog).Managed != nil)
	require.NoError(t, err)
	shared := manage.Catalog.(*qualified.SharedCatalog)
	platform := &qualified.PlatformChannels{MaintainerOrganization: cfg.ModelRoutePricing.PlatformMaintainerOrganization, ProjectID: cfg.Identity.ProjectID, Reader: read.Repository, Writer: manage.Repository, Catalog: shared, Management: manager, OpenAIResponsesRegistration: channelstore.OpenAIResponsesRegistrationEnabled(ctx, reader)}
	shared.Platform = platform
	platform.TextTests, err = qualified.NewOwnedCommerceActionTests(cfg.Identity.ProjectID, ledger, secretReader, rejectNativeFixtureTransport{t}, rejectNativeFixtureTransport{t})
	require.NoError(t, err)
	require.True(t, platform.OwnedCommerceActionEnabled("local-bootstrap-org"))
	rows, err := platform.List(ctx)
	require.NoError(t, err)
	require.Empty(t, rows)
	created, err := manager.CreateRegistration(ctx, credential.PlatformOwner, "local-operator", uuid.NewString(), credential.RegistrationInput{Template: providerpreset.PlatformBailianTextSetup, Name: "synthetic-setup-only", BaseURL: "https://workspace-example.cn-beijing.maas.aliyuncs.com/", APIKey: "synthetic-never-live"})
	require.NoError(t, err)
	require.NotEmpty(t, created.Registration.ConnectionID)
	configured, err := manager.CreateRegistration(ctx, credential.PlatformOwner, "local-operator", uuid.NewString(), credential.RegistrationInput{Template: credential.OpenAIResponsesTemplate, Name: "synthetic-openai-setup", APIKey: "synthetic-never-live"})
	require.NoError(t, err)
	require.NotEmpty(t, configured.Registration.ConnectionID)
	rows, err = platform.List(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.Nil(t, row.Publication)
		require.Empty(t, row.VerifiedTextModels)
		require.False(t, row.PlainChatVerificationAvailable)
	}
	require.Equal(t, []string{string(ai.OperationCommerceGoalDecision)}, read.EnabledPurposes("local-bootstrap-org"), "test owner exposes purpose configuration, not a qualified execution route")
	purposes, err := read.ModelPurposes(ctx, "local-bootstrap-org", string(ai.OperationCommerceGoalDecision))
	require.NoError(t, err)
	for _, option := range purposes.Options {
		require.False(t, option.Ready)
		require.Empty(t, option.Quote)
	}
	q, _, err := read.CommerceDecisionRoute(ctx, "local-bootstrap-org")
	require.Error(t, err)
	require.False(t, q.Ready)
	for _, table := range []string{"ai_invocations", "ai_route_config_current", "ai_enterprise_model_bindings"} {
		var count int64
		require.NoError(t, reader.Table(table).Count(&count).Error)
		require.Zero(t, count, "credential registration is not qualification, selection or invocation")
	}

	// Register a synthetic enterprise channel through the real management
	// owner. The new reader may resolve only an exact current metadata fact.
	owned, err := manager.CreateRegistration(ctx, "local-bootstrap-org", "local-operator", uuid.NewString(), credential.RegistrationInput{Template: credential.OfficialMiniTemplate, Name: "synthetic-owned-setup", APIKey: "synthetic-owned-never-live"})
	require.NoError(t, err)
	meta, err := shared.Managed.Metadata.Metadata(ctx, "local-bootstrap-org", owned.Connection.ConnectionID)
	require.NoError(t, err)
	resolve, ok := secretReader.(interface {
		ResolveOwnedText(context.Context, credential.Metadata) (credential.Secret, error)
	})
	require.True(t, ok)
	secret, err := resolve.ResolveOwnedText(ctx, meta)
	require.NoError(t, err)
	require.True(t, secret.Metadata == meta && secret.APIKey == "synthetic-owned-never-live")
	other := meta
	other.OrganizationID = "other-synthetic-org"
	_, err = resolve.ResolveOwnedText(ctx, other.WithIdentity())
	require.Error(t, err)
	stale := meta
	stale.Revision++
	_, err = resolve.ResolveOwnedText(ctx, stale.WithIdentity())
	require.Error(t, err)

	// Exercise the *original* ledger, as the actual runtime role, using
	// solely a synthetic strict-action receipt; there are no HTTP requests.
	now := time.Now().UTC().Truncate(time.Microsecond)
	key := uuid.NewString()
	offer := ai.ScopedCommandID("oaip-offer-", "native-v3-test", meta.OrganizationID, "local-operator", key)
	worst, ok := ai.TextTestCost(ai.CommerceActionTestInput, ai.CommerceActionTestOutput, 0, 750000, 4500000, 75000)
	require.True(t, ok)
	model := "fixture-owned-model-2026-01-01"
	fact := ai.InvocationRecord{InvocationID: ai.OwnedTextTestInvocationID(meta.OrganizationID, key), TenantID: meta.OrganizationID, UserID: "local-operator", MemberID: "fixture-member",
		StartedAt: now, BillingMode: ai.ModelUsageOnly, Outcome: ai.InvocationDispatched, Attempt: 1,
		Capability: ai.CapabilityOwnedTextVerification, Operation: ai.OperationOwnedTextVerification, ModelID: model, ProviderID: "openai", Currency: "USD",
		CredentialReference: meta.Reference, InputHash: strings.Repeat("a", 64), PromptVersion: ai.OwnedTextTestVersion, PolicyVersion: ai.OwnedCommerceActionTestPolicy, ConfigurationVersion: "fixture-model-version",
		MaximumPromptTokens: ai.CommerceActionTestInput, MaximumCompletionTokens: ai.CommerceActionTestOutput,
		PlatformVerification: &ai.PlatformVerificationEvidence{Reference: offer, ClaimRevision: offer, PriceID: offer, Account: ai.OwnedTextTestAccount(meta.OrganizationID, "openai"), ConnectionID: meta.ConnectionID, EndpointSHA: meta.EndpointDigest,
			TextTest: &ai.TextTestEvidence{RequestKey: key, Project: cfg.Identity.ProjectID, OfferID: offer, CredentialRevision: meta.Revision, RegistrationRevision: owned.Registration.Revision, Expires: now.Add(time.Minute),
				InputMicros: 750000, OutputMicros: 4500000, CachedMicros: 75000, WorstMicros: worst, Ability: ai.CommerceActionTestAbility, Owned: &ai.OwnedTextTestEvidence{Template: credential.OfficialMiniTemplate, InferenceSHA: meta.EndpointDigest, Snapshot: model, MaxInput: 272000, SourceSHA: strings.Repeat("a", 64)}}}}
	deny := func(context.Context) bool { return false }
	allow := func(context.Context) bool { return true }
	// A deliberately incomplete fixture must refuse the claim even though its
	// shared dispatch columns and permissions are already present.
	require.NoError(t, owner.Exec(`ALTER TABLE public.ai_invocations DROP CONSTRAINT ai_invocations_billing_mode_check,
		ADD CONSTRAINT ai_invocations_billing_mode_check CHECK (billing_mode IN ('platform_points','usage_only'))`).Error)
	claimed, err := ledger.ClaimTextTest(ctx, fact, allow)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped)
	require.False(t, claimed)
	_, err = productagentruntime.PrepareInvocationPlatformVerification(ctx, owner)
	require.NoError(t, err)
	claimed, err = ledger.ClaimTextTest(ctx, fact, deny)
	require.Error(t, err)
	require.False(t, claimed)
	claimed, err = ledger.ClaimTextTest(ctx, fact, allow)
	require.NoError(t, err)
	require.True(t, claimed)
	claimed, err = ledger.ClaimTextTest(ctx, fact, allow)
	require.NoError(t, err)
	require.False(t, claimed)
	require.NoError(t, ledger.CommitTextTestCount(ctx, fact, 10, allow))
	p := fact.PlatformVerification
	p.Sent, p.Passed = true, true
	p.TextTest.ReplyOK = true
	p.TextTest.InputCount = 10
	fact.Outcome, fact.FinishedAt, fact.UsageKnown = ai.InvocationSucceeded, now.Add(time.Second), true
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 10, 2, 12
	fact.BillableUsage = &ai.BillableModelUsage{MappingVersion: ai.ReferenceTextTotalsV1, Complete: true, InputText: 10, OutputText: 2}
	require.NoError(t, ledger.RecordInvocation(ctx, fact))
	receipt, found, err := ledger.FindOwnedTextTest(ctx, fact.TenantID, fact.MemberID, fact.InvocationID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, ai.InvocationSucceeded, receipt.Outcome)
	require.Equal(t, ai.ModelUsageOnly, receipt.BillingMode)
	require.Equal(t, fact.TotalTokens, receipt.TotalTokens)
	for _, scope := range [][2]string{{"other-synthetic-org", fact.MemberID}, {fact.TenantID, "other-member"}} {
		_, found, err := ledger.FindOwnedTextTest(ctx, scope[0], scope[1], fact.InvocationID)
		require.NoError(t, err)
		require.False(t, found)
	}
	require.Error(t, reader.Exec("UPDATE public.ai_invocations SET billing_mode='platform_points' WHERE false").Error)
	var count int64
	require.NoError(t, reader.Table("ai_invocations").Count(&count).Error)
	require.EqualValues(t, 1, count)
	audit := open(" dbname=" + name + " user=account_audit_product_reader password=synthetic-native-role")
	require.NoError(t, audit.Table("ai_invocations").Count(&count).Error)
	require.EqualValues(t, 1, count, "original audit owner retains historical read access")
	require.Error(t, audit.Exec("UPDATE public.ai_invocations SET outcome='failed' WHERE false").Error)
}

type rejectNativeFixtureTransport struct{ t *testing.T }

func (r rejectNativeFixtureTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.t.Fatal("native model owner preparation must not send an HTTP request")
	return nil, nil
}
