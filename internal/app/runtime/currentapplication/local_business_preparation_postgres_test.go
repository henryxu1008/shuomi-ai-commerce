package currentapplication

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/productagentruntime"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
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
		default:
			return "synthetic-native-role"
		}
	}
	for _, role := range []string{"product_agent_owner", "product_agent_runtime", "title_credential_writer", "ai_channel_secret_reader", "model_route_config_writer"} {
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
	require.NoError(t, admin.Exec("GRANT CONNECT ON DATABASE "+name+" TO product_agent_runtime,title_credential_writer,ai_channel_secret_reader,model_route_config_writer").Error)
	owner := open(" dbname=" + name)
	require.NoError(t, owner.Exec("REVOKE CREATE ON SCHEMA public FROM PUBLIC").Error)
	require.NoError(t, owner.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		if err := aistore.AutoMigrateInvocationLedger(tx); err != nil {
			return err
		}
		return tx.Exec("GRANT SELECT ON public.ai_invocations TO product_agent_runtime").Error
	}))
	_, err := productagentruntime.PrepareRun(ctx, owner)
	require.NoError(t, err)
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
	reader := open(" dbname=" + name + " user=product_agent_runtime password=synthetic-native-role")
	cfg := &Config{NativeModelOwnerCredentials: true, Identity: IdentityConfig{ProjectID: "local-bootstrap-project"}, ProductAgent: &ProductAgentConfig{}, ModelRoutePricing: &ModelRoutePricingConfig{Writer: &DatabaseConfig{User: "model_route_config_writer"}, PlatformMaintainerOrganization: "local-bootstrap-org", PlatformTextSetupTemplates: providerpreset.PlatformTextSetupTemplates()}, ChannelCredentials: &ChannelCredentialsConfig{ManagementWriter: &DatabaseConfig{User: "title_credential_writer"}, ProtectionKeyID: "local-channel-v1"}}
	require.NoError(t, cfg.loadNativeModelOwnerCredentials(nativeModelOwnerFixture(t)))
	writer := open(" dbname=" + name + " user=" + cfg.ModelRoutePricing.Writer.User + " password=" + cfg.ModelRoutePricing.Writer.Password)
	credentialWriter := open(" dbname=" + name + " user=" + cfg.ChannelCredentials.ManagementWriter.User + " password=" + cfg.ChannelCredentials.ManagementWriter.Password)
	require.Equal(t, DatabaseConfig{}, cfg.ChannelCredentials.Reader)
	catalog, err := qualified.NewCatalog(nil)
	require.NoError(t, err)
	read, manage, _, err := prepareSharedModelServices(ctx, reader, writer, catalog)
	require.NoError(t, err)
	manager, err := prepareChannelManagement(ctx, cfg, reader, credentialWriter, nil, manage.Catalog.(*qualified.SharedCatalog).Managed != nil)
	require.NoError(t, err)
	shared := manage.Catalog.(*qualified.SharedCatalog)
	platform := &qualified.PlatformChannels{MaintainerOrganization: cfg.ModelRoutePricing.PlatformMaintainerOrganization, ProjectID: cfg.Identity.ProjectID, Reader: read.Repository, Writer: manage.Repository, Catalog: shared, Management: manager, OpenAIResponsesRegistration: channelstore.OpenAIResponsesRegistrationEnabled(ctx, reader)}
	shared.Platform = platform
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
	require.Empty(t, read.EnabledPurposes("local-bootstrap-org"))
	q, _, err := read.CommerceDecisionRoute(ctx, "local-bootstrap-org")
	require.Error(t, err)
	require.False(t, q.Ready)
	for _, table := range []string{"ai_invocations", "ai_route_config_current", "ai_enterprise_model_bindings"} {
		var count int64
		require.NoError(t, reader.Table(table).Count(&count).Error)
		require.Zero(t, count, "credential registration is not qualification, selection or invocation")
	}
}
