//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPlatformTextSetupIsPersistentlyStorageOnly(t *testing.T) {
	ctx := context.Background()
	f := newResponsesFixture(t)
	// Deliberately coexist with the full legacy flags and a present reader.
	f.platform.BailianResponsesRegistration = true
	blocked := &setupOnlyLegacySpySecrets{}
	f.platform.VerificationSecrets = blocked
	require.True(t, f.platform.CanVerifyBailian())
	templates := providerpreset.PlatformTextSetupTemplates()
	require.False(t, channelstore.PlatformTextSetupRegistrationEnabled(ctx, f.db))
	_, err := f.management.WithPlatformTextSetupScopes(false, templates)
	require.Error(t, err)
	_, err = channelstore.EnablePlatformTextSetupRegistration(ctx, f.db)
	require.Error(t, err, "nonowner cannot install")
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		changed, e := channelstore.EnablePlatformTextSetupRegistration(ctx, tx)
		require.True(t, changed)
		return e
	}))
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		changed, e := channelstore.EnablePlatformTextSetupRegistration(ctx, tx)
		require.False(t, changed)
		return e
	}))
	require.True(t, channelstore.PlatformTextSetupRegistrationEnabled(ctx, f.db))
	require.True(t, channelstore.GRSaiResponsesRegistrationEnabled(ctx, f.db), "existing full flags unchanged")
	require.True(t, channelstore.BailianResponsesRegistrationEnabled(ctx, f.db))
	require.False(t, channelstore.ProviderPresetRegistrationEnabled(ctx, f.db), "separate nine-provider CHECK group not silently installed")

	active, err := f.management.WithPlatformTextSetupScopes(true, templates)
	require.NoError(t, err)
	const secret = "test-secret-isolated-v1"
	for _, tc := range []struct{ kind, id, base, canonical, model string }{
		{"Bailian", providerpreset.PlatformBailianTextSetup, "https://workspace-example.cn-beijing.maas.aliyuncs.com/", "https://workspace-example.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", credential.BailianResponsesModel},
		{"GRSai", providerpreset.PlatformGRSaiTextSetup, "", credential.GRSaiResponsesBaseURL, "gpt-6.2-sol"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			f.platform.Management = f.management
			create := map[string]string{"expectedMemberId": f.actor.EffectiveMemberID, "template": tc.id, "name": tc.kind, "apiKey": secret}
			if tc.base != "" {
				create["baseUrl"] = tc.base
			}
			key := uuid.NewString()
			status, _ := f.request("create", "", key, create)
			require.NotEqual(t, http.StatusOK, status)
			status, gated := f.request("list", "", "", nil)
			require.Equal(t, http.StatusOK, status, string(gated))
			require.NotContains(t, string(gated), "platformTextSetupTemplates")
			f.platform.Management = active

			_, err := active.CreateRegistration(ctx, "org-a", "actor", uuid.NewString(), credential.RegistrationInput{Template: tc.id, Name: "wrong", APIKey: secret, BaseURL: tc.base})
			require.Error(t, err)
			status, body := f.request("create", "", key, create)
			require.Equal(t, http.StatusOK, status, string(body))
			var data struct{ Result credential.RegistrationResult }
			require.NoError(t, json.Unmarshal(body, &data))
			reg, conn := data.Result.Registration, data.Result.Connection
			require.NotContains(t, string(body), secret)
			require.Equal(t, tc.id, reg.Template)
			require.Equal(t, tc.id, conn.Channel)
			require.Equal(t, tc.canonical, conn.BaseURL)
			require.True(t, data.Result.PresetIdentityValid())
			status, replay := f.request("create", "", key, create)
			require.Equal(t, http.StatusOK, status, string(replay))
			require.JSONEq(t, string(body), string(replay))
			status, receipt := f.request("create-receipt", "", key, nil)
			require.Equal(t, http.StatusOK, status, string(receipt))
			require.JSONEq(t, string(body), string(receipt))
			status, listed := f.request("list", "", "", nil)
			require.Equal(t, http.StatusOK, status, string(listed))
			require.Contains(t, string(listed), "platformTextSetupTemplates")
			require.Contains(t, string(listed), conn.ConnectionID)
			require.NotContains(t, string(listed), secret)

			meta, e := f.channels.Metadata(ctx, credential.PlatformOwner, conn.ConnectionID)
			require.NoError(t, e)
			_, e = f.channels.Resolve(ctx, credential.PlatformOwner, conn.ConnectionID, meta.Reference)
			require.ErrorIs(t, e, credential.ErrChanged, "setup identity cannot ever yield executable key")
			input := qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, Channel: d.PlatformChannel{ConnectionID: conn.ConnectionID, Organizations: []string{}}}
			_, e = f.platform.Publish(ctx, f.actor.UserID, uuid.NewString(), input)
			require.ErrorIs(t, e, d.ErrNeedsConfiguration, "empty organization set must not make even a draft")
			input.ModelAction, input.CapabilityProfile, input.ExpectedConnectionRevision = "register", credential.GRSaiResponsesTemplate, meta.Revision
			input.TextModel = &d.PlatformTextModelInput{Model: tc.model}
			_, e = f.platform.PublishModel(ctx, f.actor.UserID, uuid.NewString(), input, func(context.Context) bool { return true })
			require.ErrorIs(t, e, d.ErrNeedsConfiguration, "old register permission cannot qualify new identity")
			input.CapabilityProfile = qualified.BailianPlainChatDraftProfile
			if tc.kind == "Bailian" {
				k := uuid.NewString()
				permitted := func(context.Context) bool { return true }
				_, e = f.platform.PublishModel(ctx, f.actor.UserID, k, input, func(context.Context) bool { return false })
				require.ErrorIs(t, e, qualified.ErrModelQueryForbidden)
				priceAttempt := input
				priceAttempt.TextModel = &d.PlatformTextModelInput{Model: tc.model, PriceID: "must-not-price"}
				_, e = f.platform.PublishModel(ctx, f.actor.UserID, k, priceAttempt, permitted)
				require.ErrorIs(t, e, d.ErrInvalid, "draft must not accept a tariff")
				tenantAttempt := input
				tenantAttempt.TextModel = &d.PlatformTextModelInput{Model: tc.model, Organizations: []string{"org-a"}}
				_, e = f.platform.PublishModel(ctx, f.actor.UserID, k, tenantAttempt, permitted)
				require.ErrorIs(t, e, d.ErrInvalid, "draft must not open access")
				saved, e := f.platform.PublishModel(ctx, f.actor.UserID, k, input, permitted)
				require.NoError(t, e)
				require.True(t, saved.Payload.PlatformBailianChatDrafts.Valid(conn.ConnectionID, saved.ID))
				require.Equal(t, meta.Revision, saved.Payload.PlatformBailianChatDrafts.Models[0].CredentialRevision)
				again, e := f.platform.PublishModel(ctx, f.actor.UserID, k, input, permitted)
				require.NoError(t, e)
				require.Equal(t, saved.ID, again.ID)
				_, e = f.platform.BailianChatDraftReceipt(ctx, conn.ConnectionID, "outsider", k)
				require.ErrorIs(t, e, d.ErrNotFound)
				receipt, e := f.platform.BailianChatDraftReceipt(ctx, conn.ConnectionID, f.actor.UserID, k)
				require.NoError(t, e)
				require.Equal(t, saved.ID, receipt.ID)
				input.ExpectedRevision = saved.ID
				_, e = f.platform.PublishModel(ctx, f.actor.UserID, uuid.NewString(), input, permitted)
				require.ErrorIs(t, e, d.ErrConflict, "a second request cannot add a duplicate exact model")
			} else {
				_, e = f.platform.PublishModel(ctx, f.actor.UserID, uuid.NewString(), input, func(context.Context) bool { return true })
				require.ErrorIs(t, e, d.ErrConflict, "non-Bailian credential setup cannot acquire these drafts")
			}
			view, e := f.platform.List(ctx)
			require.NoError(t, e)
			for _, row := range view {
				if row.Connection.ConnectionID == conn.ConnectionID {
					require.Nil(t, row.Publication)
				}
			}
			options, e := f.service.TextChoices(ctx, "org-a")
			require.NoError(t, e)
			require.Empty(t, options.Options)
			_, e = f.platform.VerifyBailian(ctx, conn.ConnectionID, f.actor.UserID, meta.Revision, false, qualified.BailianVerificationIntent{Action: "start"}, func(context.Context) bool { return true })
			require.ErrorIs(t, e, d.ErrNotFound, "active legacy test must not request a setup credential")
			_, e = f.platform.PublishProductImagePlanningDefault(ctx, f.actor.UserID, uuid.NewString(), qualified.PlatformProductImagePublishInput{
				ExpectedRevision: d.NoRevision, Default: d.PlatformProductImageDefault{Enabled: true, ConnectionID: conn.ConnectionID, PriceID: "existing", DeadlineSeconds: 15},
			})
			require.Error(t, e, "a setup account cannot become the platform image planner")
			now := time.Now().UTC()
			quote := d.PublishedModelPrice{ID: "no-setup-price-" + tc.kind, PlatformConnectionID: conn.ConnectionID, Provider: "qwen",
				Model: tc.model, Channel: credential.BailianResponsesChannel, Region: "cn-beijing", ServiceType: "standard-sync",
				Currency: "CNY", UsageVersion: aicapability.ReferenceTextTotalsV1,
				Rates:      aicapability.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000},
				VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour), SourceURL: "https://help.aliyun.com/"}
			if tc.kind == "GRSai" {
				quote.Provider = "openai"
				quote.Channel = credential.GRSaiResponsesChannel
				quote.Region = "global"
				quote.SourceURL = "https://developers.openai.com/api/docs/pricing"
			}
			_, e = f.prices.Publish(ctx, f.actor.UserID, uuid.NewString(), d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: []d.PublishedModelPrice{quote}})
			require.ErrorIs(t, e, d.ErrNeedsConfiguration, "even a privileged admin cannot attach a price to a setup account")
			_, e = f.prices.Current(ctx)
			require.ErrorIs(t, e, d.ErrNotFound)

			// Revoking eligibility removes new saves/rotation, not original
			// receipts or the ability to disable. After a second operation the
			// original frozen receipt still uses original endpoint/revision.
			rotateKey := uuid.NewString()
			rotated, e := active.Publish(ctx, credential.PlatformOwner, f.actor.UserID, conn.ConnectionID, rotateKey, credential.ManagementInput{Action: "set-key", ExpectedRevision: 1, APIKey: "test-key-rotated"})
			require.NoError(t, e)
			require.EqualValues(t, 2, rotated.Connection.Revision)
			if tc.kind == "Bailian" {
				input.TextModel = &d.PlatformTextModelInput{Model: "post-rotation-draft"}
				_, e = f.platform.PublishModel(ctx, f.actor.UserID, uuid.NewString(), input, func(context.Context) bool { return true })
				require.ErrorIs(t, e, d.ErrConflict, "stale credential epoch cannot register a new draft")
			}
			f.platform.Management = f.management
			_, e = f.management.Publish(ctx, credential.PlatformOwner, f.actor.UserID, conn.ConnectionID, uuid.NewString(), credential.ManagementInput{Action: "set-key", ExpectedRevision: 2, APIKey: "blocked"})
			require.Error(t, e)
			disableKey := uuid.NewString()
			disabled, e := f.management.Publish(ctx, credential.PlatformOwner, f.actor.UserID, conn.ConnectionID, disableKey, credential.ManagementInput{Action: "disable", ExpectedRevision: 2})
			require.NoError(t, e)
			require.False(t, disabled.Connection.Enabled)
			historical, e := f.management.Receipt(ctx, credential.PlatformOwner, f.actor.UserID, conn.ConnectionID, rotateKey)
			require.NoError(t, e)
			require.Equal(t, rotated, historical)
			old, e := f.management.RegistrationReceipt(ctx, credential.PlatformOwner, f.actor.UserID, key)
			require.NoError(t, e)
			require.Equal(t, data.Result, old)
			require.True(t, old.Connection.Enabled, "the original receipt is frozen")
			require.Zero(t, blocked.reads)
		})
	}
}

// The browser integration exercises the actual platform routes and a fresh
// loopback PostgreSQL. Network access and SDK verification are never composed.
type setupCatalog struct{ channelModelQuery }

func (*setupCatalog) PlatformBailianDirectoryTarget(org string, c credential.ManagedConnection) bool {
	return org == "setup-browser-org" && c.Registration != nil && c.Registration.Template == providerpreset.PlatformBailianTextSetup
}
func (*setupCatalog) ListPlatformBailianDirectory(ctx context.Context, org, id string, revision int64, page int, authorize func(context.Context) bool) (qualified.PlatformBailianDirectoryResult, error) {
	if org != "setup-browser-org" || !credential.IsRegisteredConnection(id) || revision != 1 || page != 1 || !authorize(ctx) {
		return qualified.PlatformBailianDirectoryResult{}, qualified.ErrModelQueryForbidden
	}
	return qualified.PlatformBailianDirectoryResult{Page: 1, Status: "listed", Models: []string{"fixture-bailian-reviewed-name", "fixture-draft-receipt"}}, nil
}

func TestPlatformBailianSavedAccountVisibleInBrowser(t *testing.T) {
	if os.Getenv("RUN_PLATFORM_BAILIAN_SETUP_BROWSER") != "1" {
		t.Skip("requires the isolated platform setup browser")
	}
	ctx := t.Context()
	const org, project, member, user = "setup-browser-org", "setup-browser-project", "setup-browser-member", "setup-browser-admin"
	f := newResponsesFixture(t)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		_, err := channelstore.EnablePlatformTextSetupRegistration(ctx, tx)
		return err
	}))
	management, err := f.management.WithPlatformTextSetupScopes(true, []string{providerpreset.PlatformBailianTextSetup})
	require.NoError(t, err)
	f.platform.Management = management
	require.NoError(t, f.db.Exec(`ALTER ROLE product_agent_runtime LOGIN PASSWORD 'fixture-bailian-role';
		ALTER ROLE model_route_config_writer LOGIN PASSWORD 'fixture-bailian-role'`).Error)
	require.NoError(t, f.db.Exec(routestore.GrantSQL("product_agent_runtime", false)+routestore.GrantSQL("model_route_config_writer", true)).Error)
	open := func(role string) *gorm.DB {
		dsn := fmt.Sprintf("host=127.0.0.1 port=%d user=%s password=fixture-bailian-role dbname=issue347 sslmode=disable", f.postgresPort, role)
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		pool.SetMaxOpenConns(3)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	reader, writer := open("product_agent_runtime"), open("model_route_config_writer")
	f.platform.Reader, err = routestore.New(reader)
	require.NoError(t, err)
	f.platform.Writer, err = routestore.New(writer)
	require.NoError(t, err)
	require.ErrorContains(t, reader.Exec("SELECT secret_ciphertext FROM public.ai_channel_connections WHERE false").Error, "permission denied")
	require.ErrorContains(t, writer.Exec("SELECT secret_ciphertext FROM public.ai_channel_connections WHERE false").Error, "permission denied")
	require.ErrorContains(t, reader.Exec("UPDATE public.ai_route_config_current SET revision_id='' WHERE false").Error, "permission denied")
	f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
	first, err := f.management.CreateRegistration(ctx, credential.PlatformOwner, user, uuid.NewString(),
		credential.RegistrationInput{Template: credential.OfficialMiniTemplate, Name: "已有 OpenAI", APIKey: "synthetic-openai-existing"})
	require.NoError(t, err)
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	grant := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}
	load := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{grant}}
	module := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(load, project, "v1", nil),
		services: ModelRoutePricingDependencies{Shared: f.service, Prices: f.prices, ModelQuery: &setupCatalog{}, PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: org, ProjectID: project}}}
	viewer := authidentity.AuthenticatedIdentity{UserID: user, HomeOrganizationID: org, EffectiveOrganizationID: org, TenantID: org, EffectiveMemberID: member,
		Roles: grant.Roles, OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: time.Now().Add(time.Hour)}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-fixture" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), viewer))
	})
	for _, route := range module.routes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	server := httptest.NewServer(router)
	defer server.Close()
	runModelSettingsBrowserFixture(t, server.URL, "platform-registered-models.fixture.config.ts", "PLATFORM_MODELS", "PLATFORM_MODELS_FIXTURE_BAILIAN_SETUP=1")
	rows, err := f.platform.List(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, row := range rows {
		if row.Connection.ConnectionID == first.Connection.ConnectionID {
			continue
		}
		require.Equal(t, "阿里云百炼", row.Connection.Registration.Name)
		require.Equal(t, providerpreset.PlatformBailianTextSetup, row.Connection.Registration.Template)
		require.True(t, row.Connection.Enabled && row.Connection.KeyPresent)
		require.Nil(t, row.Publication)
		require.Nil(t, row.RegisteredText)
		require.False(t, row.PlainChatVerificationAvailable)
	}
	var routeRows int64
	require.NoError(t, f.db.Table("public.ai_route_config_current").Count(&routeRows).Error)
	require.EqualValues(t, 1, routeRows, "only the management draft scope has been written")
	var cap string
	require.NoError(t, f.db.Raw("SELECT capability FROM public.ai_route_config_current").Scan(&cap).Error)
	require.Contains(t, cap, "ai.models.platform-bailian-chat-drafts.")
	options, err := f.service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Empty(t, options.Options)
}
