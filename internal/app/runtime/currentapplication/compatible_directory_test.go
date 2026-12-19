package currentapplication

import (
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCompatibleDirectoryRequiresExactChatScope(t *testing.T) {
	cfg, _ := channelProvisionFixture()
	reader := cfg.ProductAgent.Database
	reader.MaxConnections = 2
	reader.User = "ai_channel_secret_reader"
	cfg.ChannelCredentials.Reader = reader
	grant := qualified.CompatibleModelDirectoryGrant{ConnectionID: "uc-11111111-1111-8111-8111-111111111111", Revision: 1}
	w := &AIWorkbenchConfig{RegisteredPlainChatEnabled: true, AllowManualChatCompletions: true, PlainReplyOrganizationID: "org", CompatibleModelDirectory: &grant}
	cfg.AIWorkbench = w
	stores := &directoryStores{}
	managed := &qualified.ManagedDefinitions{Registrations: stores, Metadata: stores}
	require.NoError(t, w.validateCompatibleDirectory(cfg))
	query, err := prepareChannelModelQuery(cfg, nil, managed, nil, stores)
	require.NoError(t, err)
	require.NotNil(t, query)
	require.Nil(t, query.Target(credential.ManagedConnection{}))
	require.False(t, query.DirectoryTarget("org", "org", credential.ManagedConnection{}))
	for _, change := range []func(*AIWorkbenchConfig){
		func(w *AIWorkbenchConfig) { w.AllowManualChatCompletions = false },
		func(w *AIWorkbenchConfig) { w.RegisteredPlainChatEnabled = false },
		func(w *AIWorkbenchConfig) { w.PlainReplyOrganizationID = credential.PlatformOwner },
		func(w *AIWorkbenchConfig) { w.CompatibleModelDirectory.Revision = 0 },
		func(w *AIWorkbenchConfig) { w.CompatibleModelDirectory.ConnectionID = "*" },
	} {
		altered, copy := *w, grant
		altered.CompatibleModelDirectory = &copy
		change(&altered)
		require.Error(t, altered.validateCompatibleDirectory(cfg))
	}
}
