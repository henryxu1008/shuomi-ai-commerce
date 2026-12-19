package currentapplication

import (
	"context"
	"testing"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type bailianCatalogStub struct{ directoryStores }

func (*bailianCatalogStub) ResolvePlatformBailianDirectory(context.Context, credential.Metadata) (credential.Secret, error) {
	panic("mounting must not read a credential")
}

func TestBailianDirectoryDefaultOffAndDedicatedGrantDoesNotEnableExecution(t *testing.T) {
	cfg, _ := channelProvisionFixture()
	cfg.Identity.ProjectID = "project"
	cfg.ModelRoutePricing.PlatformMaintainerOrganization = "maintainer"
	reader := cfg.ProductAgent.Database
	reader.User = "ai_channel_secret_reader"
	reader.MaxConnections = 2
	cfg.ChannelCredentials.Reader = reader
	stores := &bailianCatalogStub{}
	managed := &qualified.ManagedDefinitions{Registrations: stores, Metadata: stores}
	query, e := prepareChannelModelQuery(cfg, nil, managed, nil, stores)
	require.NoError(t, e)
	require.Nil(t, query)
	require.False(t, cfg.hasOfficialDirectoryGrant())
	const id = "uc-11111111-1111-8111-8111-111111111111"
	grant := qualified.PlatformBailianDirectoryGrant{OrganizationID: "maintainer", ConnectionID: id, Revision: 3}
	cfg.ChannelCredentials.PlatformBailianDirectory = &grant
	require.NoError(t, cfg.validateChannelCredentials())
	require.False(t, cfg.needsChannelSecrets())
	require.False(t, cfg.channelModelQueryEnabled())
	require.Nil(t, cfg.platformVerificationSecrets(stores))
	require.False(t, cfg.hasOpenAIPlatformTextProbe())
	opened := 0
	_, _, e = openChannelCredentials(context.Background(), cfg, func(_ context.Context, received DatabaseConfig) (*gorm.DB, error) {
		opened++
		require.Equal(t, reader, received)
		return nil, credential.ErrUnavailable
	})
	require.ErrorIs(t, e, credential.ErrUnavailable)
	require.Equal(t, 1, opened)
	query, e = prepareChannelModelQuery(cfg, nil, managed, nil, nil)
	require.NoError(t, e)
	require.Nil(t, query)
	query, e = prepareChannelModelQuery(cfg, nil, managed, nil, &directoryStores{})
	require.ErrorIs(t, e, credential.ErrUnavailable)
	require.Nil(t, query)
	query, e = prepareChannelModelQuery(cfg, nil, managed, nil, stores)
	require.NoError(t, e)
	require.NotNil(t, query)
	const channel = providerpreset.PlatformBailianTextSetup
	c := credential.ManagedConnection{OrganizationID: credential.PlatformOwner, ConnectionID: id, Provider: "bailian", Channel: channel,
		Revision: 3, Enabled: true, KeyPresent: true, Region: "cn-beijing", Account: "default", BaseURL: "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
		Registration: &credential.Registration{OrganizationID: credential.PlatformOwner, ConnectionID: id, Template: channel, Revision: 1}}
	require.True(t, query.PlatformBailianDirectoryTarget(grant.OrganizationID, c))
	require.False(t, query.DirectoryTarget(grant.OrganizationID, credential.PlatformOwner, c))
	require.False(t, query.PlatformBailianDirectoryTarget("enterprise", c))
	c.Revision++
	require.False(t, query.PlatformBailianDirectoryTarget(grant.OrganizationID, c))
	cfg.ChannelCredentials.Reader.User = "title_credential_writer"
	require.Error(t, cfg.validateChannelCredentials())
	cfg.ChannelCredentials.Reader = reader
	grant.OrganizationID = credential.PlatformOwner
	require.Error(t, cfg.validateChannelCredentials())
}
