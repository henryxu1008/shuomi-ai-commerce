package currentapplication

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestLoadPlatformBailianDirectoryEnvironmentUsesExplicitReadScopeOnly(t *testing.T) {
	const grant = `{"organizationId":"maintainer","connectionId":"uc-11111111-1111-8111-8111-111111111111","revision":3}`
	cfg, _ := channelProvisionFixture()
	owner := cfg.SourceAccountDatabase
	owner.User = "commercial_owner_runtime"
	cfg.CommercialOwnerDatabase = &owner
	cfg.Identity.ProjectID = "project"
	cfg.ModelRoutePricing.PlatformMaintainerOrganization = "maintainer"
	cfg.ChannelCredentials.Reader = cfg.ProductAgent.Database
	cfg.ChannelCredentials.Reader.User = "ai_channel_secret_reader"
	cfg.ChannelCredentials.Reader.MaxConnections = 2
	manifest := func(c *Config) string {
		data, e := json.Marshal(c)
		require.NoError(t, e)
		return writeManifest(t, string(data))
	}
	before := manifest(cfg)
	original, e := os.ReadFile(before)
	require.NoError(t, e)
	t.Setenv(platformBailianDirectoryEnvironment, "")
	disabled, e := LoadConfig(before)
	require.NoError(t, e)
	require.Nil(t, disabled.platformBailianDirectoryGrant())
	t.Setenv(platformBailianDirectoryEnvironment, grant)
	enabled, e := LoadConfig(before)
	require.NoError(t, e)
	want := qualified.PlatformBailianDirectoryGrant{OrganizationID: "maintainer", ConnectionID: "uc-11111111-1111-8111-8111-111111111111", Revision: 3}
	require.Equal(t, &want, enabled.platformBailianDirectoryGrant())
	require.False(t, enabled.needsChannelSecrets())
	require.False(t, enabled.channelModelQueryEnabled())
	require.Nil(t, enabled.platformVerificationSecrets(&directoryStores{}))
	unchanged, e := os.ReadFile(before)
	require.NoError(t, e)
	require.Equal(t, original, unchanged)
	body, e := DecodeConfigDocument(original)
	require.NoError(t, e)
	require.Nil(t, body.platformBailianDirectoryGrant(), "manifest-only readers unaffected")
	cfg.ChannelCredentials.PlatformBailianDirectory = &want
	fileWithGrant := manifest(cfg)
	match, e := LoadConfig(fileWithGrant)
	require.NoError(t, e)
	require.Equal(t, &want, match.platformBailianDirectoryGrant())
	t.Setenv(platformBailianDirectoryEnvironment, strings.Replace(grant, `"revision":3`, `"revision":4`, 1))
	_, e = LoadConfig(fileWithGrant)
	require.ErrorContains(t, e, "conflicts")
	t.Setenv(platformBailianDirectoryEnvironment, strings.Replace(grant, "maintainer", "wrong-maintainer", 1))
	_, e = LoadConfig(before)
	require.Error(t, e)
	t.Setenv(platformBailianDirectoryEnvironment, grant)
	cfg.ChannelCredentials.PlatformBailianDirectory = nil
	cfg.ChannelCredentials.Reader.User = "title_credential_writer"
	_, e = LoadConfig(manifest(cfg))
	require.Error(t, e, "environment grants cannot bypass the existing DB role admission")
	for _, input := range []string{"null", `{"organizationId":""}`, grant + "{}", strings.Replace(grant, "organizationId", "OrganizationId", 1),
		strings.Replace(grant, `"revision":3`, `"revision":3,"revision":3`, 1),
		strings.Replace(grant, `"revision":3`, `"revision":3,"apiKey":"synthetic-wrong-field"`, 1), strings.Repeat("x", 513)} {
		t.Setenv(platformBailianDirectoryEnvironment, input)
		_, e = LoadConfig(before)
		require.ErrorContains(t, e, "invalid platform Bailian directory environment")
		require.NotContains(t, e.Error(), "synthetic-wrong-field")
	}
}
