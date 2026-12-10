package productagentruntime

import (
	"bytes"
	"context"
	"testing"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestPrepareManagedChannelsPreservesRouteOwnerBoundary(t *testing.T) {
	ctx := context.Background()
	f := newPrepareFixture(t, "run")
	_, err := PrepareRun(ctx, f.db)
	require.NoError(t, err)
	// The retained route tables belong to the original configuration owner.
	require.NoError(t, routestore.InstallSchema(ctx, f.db))
	require.NoError(t, f.db.Exec(`CREATE ROLE model_route_config_writer NOLOGIN;
 GRANT USAGE ON SCHEMA public TO model_route_config_writer;
 GRANT SELECT ON public.ai_route_config_revisions, public.ai_route_config_current
 TO model_route_config_writer, product_agent_runtime;
 GRANT SELECT ON public.ai_channel_credential_bindings TO model_route_config_writer`).Error)
	tables := []string{"public.ai_route_config_current", "public.ai_route_config_revisions", "public.ai_channel_connections"}
	before := retainedSnapshot(t, f.db, tables)
	var oldRead bool
	require.NoError(t, f.db.Raw("SELECT has_table_privilege('product_agent_owner','public.ai_route_config_current','SELECT')").Scan(&oldRead).Error)
	require.False(t, oldRead)

	result, err := PrepareManagedModelChannels(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "CREATED", result.Outcome)
	require.Equal(t, before, retainedSnapshot(t, f.db, tables))
	require.True(t, routestore.ManagedChannelSchemaInstalled(ctx, f.db))
	require.NoError(t, verifyObjectBounds(f.db, "model_route_config_writer"))
	require.NoError(t, f.db.Exec("GRANT UPDATE(billing_mode) ON public.ai_invocations TO model_route_config_writer").Error)
	require.ErrorContains(t, verifyObjectBounds(f.db, "model_route_config_writer"), "unapproved UPDATE authority on public.ai_invocations")
	require.NoError(t, f.db.Exec("REVOKE UPDATE(billing_mode) ON public.ai_invocations FROM model_route_config_writer").Error)

	verified, err := PrepareOwnedGRSaiProductImage(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "VERIFIED", verified.Outcome)
	runtime := f.role(t, "product_agent_runtime")
	require.True(t, channelstore.GRSaiImageRegistrationEnabled(ctx, runtime))
	protection, err := channelstore.NewProtection("synthetic-key", bytes.Repeat([]byte{1}, 32))
	require.NoError(t, err)
	channels, err := channelstore.New(f.role(t, "title_credential_writer"), protection)
	require.NoError(t, err)
	legacy, err := credential.NewRegistrationCommand("org-one", "actor", "first", credential.RegistrationInput{
		Template: credential.OfficialMiniTemplate, Name: "existing", APIKey: "synthetic-legacy-key",
	})
	require.NoError(t, err)
	existing, err := channels.CreateRegistration(ctx, legacy)
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(`ALTER TABLE public.ai_channel_registrations
DROP CONSTRAINT ai_channel_registrations_template_check,
ADD CONSTRAINT ai_channel_registrations_template_check CHECK (template IN ('openai-mini-v1','openai-compatible-mini-v1'))`).Error)
	require.False(t, channelstore.GRSaiImageRegistrationEnabled(ctx, runtime))
	owned, err := credential.NewRegistrationCommand("org-one", "actor", "second", credential.RegistrationInput{
		Template: credential.GRSaiImageTemplate, Name: "enterprise image", APIKey: "synthetic-provider-key",
	})
	require.NoError(t, err)
	_, err = channels.CreateRegistration(ctx, owned)
	require.Error(t, err, "the retained check rejects the new template before explicit preparation")
	updated, err := PrepareOwnedGRSaiProductImage(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "UPDATED", updated.Outcome)
	require.True(t, channelstore.GRSaiImageRegistrationEnabled(ctx, runtime))
	preserved, err := channels.Registration(ctx, existing.Registration.OrganizationID, existing.Registration.ConnectionID)
	require.NoError(t, err)
	require.Equal(t, existing.Registration, preserved)
	created, err := channels.CreateRegistration(ctx, owned)
	require.NoError(t, err)
	require.Equal(t, credential.GRSaiImageTemplate, created.Registration.Template)
	verified, err = PrepareOwnedGRSaiProductImage(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "VERIFIED", verified.Outcome)

	require.False(t, channelstore.ToAPIsImageRegistrationEnabled(ctx, runtime))
	toapis, err := credential.NewRegistrationCommand("org-one", "actor", "third", credential.RegistrationInput{
		Template: credential.ToAPIsImageTemplate, Name: "ToAPIs image", APIKey: "synthetic-toapis-key",
	})
	require.NoError(t, err)
	_, err = channels.CreateRegistration(ctx, toapis)
	require.Error(t, err)
	updated, err = PrepareOwnedToAPIsProductImage(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "UPDATED", updated.Outcome)
	require.True(t, channelstore.ToAPIsImageRegistrationEnabled(ctx, runtime))
	require.True(t, channelstore.GRSaiImageRegistrationEnabled(ctx, runtime))
	toapisResult, err := channels.CreateRegistration(ctx, toapis)
	require.NoError(t, err)
	require.Equal(t, "https://api.toapis.cn", toapisResult.Connection.BaseURL)
	require.NotEqual(t, created.Registration.ConnectionID, toapisResult.Registration.ConnectionID)
	for _, want := range []credential.Registration{existing.Registration, created.Registration, toapisResult.Registration} {
		got, err := channels.Registration(ctx, want.OrganizationID, want.ConnectionID)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	verified, err = PrepareOwnedToAPIsProductImage(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "VERIFIED", verified.Outcome)
	verified, err = PrepareOwnedGRSaiProductImage(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "VERIFIED", verified.Outcome)

	require.False(t, channelstore.PlatformGRSaiImageRegistrationEnabled(ctx, runtime))
	platform, err := credential.NewRegistrationCommand(credential.PlatformOwner, "actor", "fourth", credential.RegistrationInput{
		Template: credential.PlatformGRSaiImageTemplate, Name: "Platform image", APIKey: "synthetic-platform-key",
	})
	require.NoError(t, err)
	_, err = channels.CreateRegistration(ctx, platform)
	require.Error(t, err)
	updated, err = PreparePlatformGRSaiProductImage(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "UPDATED", updated.Outcome)
	require.True(t, channelstore.PlatformGRSaiImageRegistrationEnabled(ctx, runtime))
	platformResult, err := channels.CreateRegistration(ctx, platform)
	require.NoError(t, err)
	require.Equal(t, credential.PlatformGRSaiImageTemplate, platformResult.Registration.Template)
	require.NotEqual(t, created.Registration.ConnectionID, platformResult.Registration.ConnectionID)
	for _, want := range []credential.Registration{existing.Registration, created.Registration, toapisResult.Registration} {
		got, err := channels.Registration(ctx, want.OrganizationID, want.ConnectionID)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	verified, err = PreparePlatformGRSaiProductImage(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "VERIFIED", verified.Outcome)
}
