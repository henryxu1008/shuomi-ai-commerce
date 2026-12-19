package currentapplication

import (
	"context"
	"encoding/json"
	"testing"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type directoryStores struct {
	credential.SecretReader
	credential.MetadataReader
	credential.RegistrationReader
}

func TestDirectoryOnlyNeverEnablesProbesOrConsumers(t *testing.T) {
	cfg, _ := channelProvisionFixture()
	cfg.Identity.ProjectID = "project"
	reader := cfg.ProductAgent.Database
	reader.MaxConnections = 2
	reader.User = "ai_channel_secret_reader"
	cfg.ChannelCredentials.Reader = reader
	stores := &directoryStores{}
	managed := &qualified.ManagedDefinitions{Registrations: stores, Metadata: stores}
	query, err := prepareChannelModelQuery(cfg, nil, managed, nil, stores)
	require.NoError(t, err)
	require.Nil(t, query)
	g := qualified.OfficialModelDirectoryGrant{Scope: "enterprise", OrganizationID: "org", ConnectionID: "uc-11111111-1111-8111-8111-111111111111", Template: credential.OfficialMiniTemplate, Revision: 2}
	cfg.ChannelCredentials.OfficialOpenAIDirectory = &g
	require.NoError(t, cfg.validateChannelCredentials())
	require.False(t, cfg.needsChannelSecrets())
	require.False(t, cfg.channelModelQueryEnabled())
	require.Nil(t, cfg.platformVerificationSecrets(stores))
	require.False(t, cfg.channelManagementEnabled())
	opens := 0
	_, _, err = openChannelCredentials(context.Background(), cfg, func(_ context.Context, in DatabaseConfig) (*gorm.DB, error) {
		opens++
		require.Equal(t, reader, in)
		return nil, credential.ErrUnavailable
	})
	require.ErrorIs(t, err, credential.ErrUnavailable)
	require.Equal(t, 1, opens)
	query, err = prepareChannelModelQuery(cfg, nil, managed, nil, nil)
	require.NoError(t, err)
	require.Nil(t, query, "an unavailable optional reader never opens a query")
	query, err = prepareChannelModelQuery(cfg, nil, managed, nil, stores)
	require.NoError(t, err)
	require.NotNil(t, query)
	target := credential.ManagedConnection{OrganizationID: "org", ConnectionID: g.ConnectionID, Revision: 2, Enabled: true, KeyPresent: true, Provider: "openai", Channel: credential.OfficialOpenAIChannel, BaseURL: credential.OfficialOpenAIBaseURL, Region: "global",
		Registration: &credential.Registration{OrganizationID: "org", ConnectionID: g.ConnectionID, Template: g.Template, Revision: 1}, Models: []credential.ManagedModel{{ID: "um-11111111-1111-8111-8111-111111111111", Version: "v1", Category: "text", Model: qualified.OpenAIQueryModel}}}
	require.True(t, query.DirectoryTarget("org", "org", target))
	require.Nil(t, query.Target(target))
	for _, alter := range []func(*qualified.OfficialModelDirectoryGrant){
		func(g *qualified.OfficialModelDirectoryGrant) { g.OrganizationID = credential.PlatformOwner },
		func(g *qualified.OfficialModelDirectoryGrant) { g.Scope = "platform" },
		func(g *qualified.OfficialModelDirectoryGrant) { g.Scope = "*" },
		func(g *qualified.OfficialModelDirectoryGrant) { g.Template = credential.CompatibleMiniTemplate },
		func(g *qualified.OfficialModelDirectoryGrant) { g.Template = credential.OpenAIResponsesTemplate },
		func(g *qualified.OfficialModelDirectoryGrant) { g.ConnectionID = "openai" },
		func(g *qualified.OfficialModelDirectoryGrant) { g.Revision = 0 },
	} {
		bad := g
		alter(&bad)
		cfg.ChannelCredentials.OfficialOpenAIDirectory = &bad
		require.Error(t, cfg.validateChannelCredentials())
	}
	g.Scope = "platform"
	g.Template = credential.OpenAIResponsesTemplate
	cfg.ChannelCredentials.OfficialOpenAIDirectory = &g
	cfg.ModelRoutePricing.PlatformMaintainerOrganization = g.OrganizationID
	require.NoError(t, cfg.validateChannelCredentials())
	cfg.ChannelCredentials.Reader.User = "title_credential_writer"
	require.Error(t, cfg.validateChannelCredentials())
}

func TestOfficialDirectoryGrantSlotsKeepOldAndNewConfigSeparate(t *testing.T) {
	for _, tc := range []struct {
		name, legacyScope, newScope                   string
		newOrg                                        string
		sameConnection, missingProject, invalidReader bool
		wantEnterprise, wantPlatform, invalid         bool
	}{
		{name: "default-off"},
		{name: "legacy enterprise only", legacyScope: "enterprise", wantEnterprise: true},
		{name: "legacy platform only", legacyScope: "platform", wantPlatform: true},
		{name: "independent platform only", newScope: "platform", wantPlatform: true},
		{name: "both with same actual maintainer organization", legacyScope: "enterprise", newScope: "platform", wantEnterprise: true, wantPlatform: true},
		{name: "new field is platform only", newScope: "enterprise", invalid: true},
		{name: "reject duplicate platform even with different account", legacyScope: "platform", newScope: "platform", invalid: true},
		{name: "reject same connection across owners", legacyScope: "enterprise", newScope: "platform", sameConnection: true, invalid: true},
		{name: "reject another actual maintainer", legacyScope: "enterprise", newScope: "platform", newOrg: "other-org", invalid: true},
		{name: "reject storage sentinel as actual maintainer", newScope: "platform", newOrg: credential.PlatformOwner, invalid: true},
		{name: "reject missing project", newScope: "platform", missingProject: true, invalid: true},
		{name: "requires original bounded reader", newScope: "platform", invalidReader: true, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _ := channelProvisionFixture()
			cfg.Identity.ProjectID = "project"
			cfg.ModelRoutePricing.PlatformMaintainerOrganization = "org"
			if tc.missingProject {
				cfg.Identity.ProjectID = ""
			}
			reader := cfg.ProductAgent.Database
			reader.MaxConnections = 2
			reader.User = "ai_channel_secret_reader"
			if tc.invalidReader {
				reader.User = "title_credential_writer"
			}
			cfg.ChannelCredentials.Reader = reader
			makeGrant := func(scope, id, org string) *qualified.OfficialModelDirectoryGrant {
				if scope == "" {
					return nil
				}
				return &qualified.OfficialModelDirectoryGrant{Scope: scope, OrganizationID: org, ConnectionID: id, Revision: 2, Template: credential.OfficialMiniTemplate}
			}
			const ent = "uc-11111111-1111-8111-8111-111111111111"
			const platform = "uc-22222222-2222-8222-8222-222222222222"
			org := tc.newOrg
			if org == "" {
				org = "org"
			}
			id := platform
			if tc.sameConnection {
				id = ent
			}
			cfg.ChannelCredentials.OfficialOpenAIDirectory = makeGrant(tc.legacyScope, ent, "org")
			cfg.ChannelCredentials.OfficialOpenAIPlatformDirectory = makeGrant(tc.newScope, id, org)
			// Exercise the private JSON shape as used by existing deployments.
			data, err := json.Marshal(cfg.ChannelCredentials)
			require.NoError(t, err)
			var cc ChannelCredentialsConfig
			require.NoError(t, json.Unmarshal(data, &cc))
			require.Equal(t, cfg.ChannelCredentials, &cc)
			cfg.ChannelCredentials = &cc
			validation := cfg.validateChannelCredentials()
			opens := 0
			_, _, err = openChannelCredentials(context.Background(), cfg, func(_ context.Context, passed DatabaseConfig) (*gorm.DB, error) {
				opens++
				require.Equal(t, reader, passed)
				return nil, credential.ErrUnavailable
			})
			if tc.invalid {
				require.Error(t, validation)
				require.ErrorIs(t, err, credential.ErrUnavailable)
				require.Zero(t, opens)
				return
			}
			require.NoError(t, validation)
			require.False(t, cfg.needsChannelSecrets())
			require.False(t, cfg.channelModelQueryEnabled())
			if !tc.wantEnterprise && !tc.wantPlatform {
				require.NoError(t, err)
				require.Zero(t, opens)
			} else {
				require.ErrorIs(t, err, credential.ErrUnavailable)
				require.Equal(t, 1, opens)
			}
			stores := &directoryStores{}
			require.Nil(t, cfg.platformVerificationSecrets(stores))
			query, err := prepareChannelModelQuery(cfg, nil, &qualified.ManagedDefinitions{Registrations: stores, Metadata: stores}, nil, stores)
			require.NoError(t, err)
			row := func(owner, id string) credential.ManagedConnection {
				return credential.ManagedConnection{OrganizationID: owner, ConnectionID: id, Region: "global", Provider: "openai", Channel: credential.OfficialOpenAIChannel,
					BaseURL: credential.OfficialOpenAIBaseURL, Revision: 2, Enabled: true, KeyPresent: true,
					Registration: &credential.Registration{OrganizationID: owner, ConnectionID: id, Revision: 1, Template: credential.OfficialMiniTemplate}}
			}
			platformID := platform
			if tc.legacyScope == "platform" {
				platformID = ent
			}
			require.Equal(t, tc.wantEnterprise, query.DirectoryTarget("org", "org", row("org", ent)))
			require.Equal(t, tc.wantPlatform, query.DirectoryTarget("org", credential.PlatformOwner, row(credential.PlatformOwner, platformID)))
			require.False(t, query.DirectoryTarget("other-org", credential.PlatformOwner, row(credential.PlatformOwner, platformID)))
			require.Nil(t, query.Target(row(credential.PlatformOwner, platformID)))
		})
	}
}
