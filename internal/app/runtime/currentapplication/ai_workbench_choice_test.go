package currentapplication

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestAIWorkbenchIntentOnlyChoiceConfigKeepsOtherModelRoutesClosed(t *testing.T) {
	cfg := agentRuntimeConfig()
	cfg.ProductAgent = &ProductAgentConfig{Database: cfg.ProductAgent.Database}
	cfg.ProductAgent.Database.User = "product_agent_runtime"
	workbenchDB, priceDB, channelWriter, channelReader := cfg.ProductAgent.Database, cfg.ProductAgent.Database, cfg.ProductAgent.Database, cfg.ProductAgent.Database
	workbenchDB.User = "ai_workbench_runtime"
	priceDB.User, priceDB.MaxConnections = "model_route_config_writer", 2
	channelWriter.User, channelWriter.MaxConnections = "title_credential_writer", 2
	channelReader.User, channelReader.MaxConnections = "ai_channel_secret_reader", 2
	cfg.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &priceDB, PlatformMaintainerOrganization: "org"}
	cfg.ChannelCredentials = &ChannelCredentialsConfig{
		Reader: channelReader, ManagementWriter: &channelWriter, ProtectionKeyID: "fixture-v1",
		ProtectionKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))),
	}
	const connection = "uc-bbbbbbbb-bbbb-8bbb-bbbb-bbbbbbbbbbbb"
	binding := &qualified.StoreRouteChoiceBinding{
		Organizations: []string{"org"}, ConnectionID: connection, CredentialVersion: "fixture-v1",
		Model: aicapability.BailianSystemOneChoiceModel, PriceID: "fixture-price", Qualification: "fixture-purpose-v1", ValidUntil: time.Now().Add(time.Hour),
		MaximumTokens: 4096, MaximumBytes: 8192, ResponseBytes: 8192, DeadlineSeconds: 10,
		Policy: aicapability.SharedPlatformSendPolicy{Account: "fixture-payer", Window: time.Hour, ActualLimitMicropoints: 100_000, MaxInFlight: 1},
		SystemOne: &qualified.BailianSystemOneChoiceEvidence{
			Version: "fixture-purpose-v1", ConnectionID: connection, CredentialVersion: "fixture-v1",
			Account: "fixture-payer", EndpointDigest: strings.Repeat("a", 64), PriceVersion: "fixture-price-v1",
		},
	}
	cfg.AIWorkbench = &AIWorkbenchConfig{
		Enabled: true, AllowedOrganizationIDs: []string{"org"}, Database: workbenchDB, StoreRouteChoice: binding,
	}
	require.NoError(t, cfg.validate())
	require.True(t, cfg.needsChannelSecrets())
	require.False(t, cfg.ProductAgent.Enabled)
	for name, change := range map[string]func(*AIWorkbenchConfig){
		"conversation-only": func(c *AIWorkbenchConfig) { c.ConversationOnly = true },
		"turns":             func(c *AIWorkbenchConfig) { c.ChatTurnsEnabled = true },
		"planning": func(c *AIWorkbenchConfig) {
			c.PlanningTextPolicies = map[string]governed.RoutePolicy{"org": {}}
		},
		"other organizations": func(c *AIWorkbenchConfig) { c.AllowedOrganizationIDs = []string{"other"} },
	} {
		t.Run(name, func(t *testing.T) {
			copy := *cfg.AIWorkbench
			change(&copy)
			invalid := *cfg
			invalid.AIWorkbench = &copy
			require.Error(t, invalid.validate())
		})
	}
}

func TestStoreRouteChoiceApprovalTargetNeedsNoExecutionCredentialReader(t *testing.T) {
	cfg := agentRuntimeConfig()
	cfg.ProductAgent = &ProductAgentConfig{Database: cfg.ProductAgent.Database}
	cfg.ProductAgent.Database.User = "product_agent_runtime"
	workbenchDB, priceDB, channelWriter := cfg.ProductAgent.Database, cfg.ProductAgent.Database, cfg.ProductAgent.Database
	workbenchDB.User = "ai_workbench_runtime"
	priceDB.User, priceDB.MaxConnections = "model_route_config_writer", 2
	channelWriter.User, channelWriter.MaxConnections = "title_credential_writer", 2
	cfg.AIWorkbench = &AIWorkbenchConfig{Enabled: true, ConversationOnly: true, AllowedOrganizationIDs: []string{"org"}, Database: workbenchDB}
	target := &d.BailianStoreRouteChoiceApproval{
		Enabled: true, OrganizationID: "org", Operation: aicapability.OperationAIWorkbenchStoreRoute, Capability: aicapability.CapabilityDecision,
		Model: aicapability.BailianSystemOneChoiceModel, Region: credential.BailianResponsesRegion,
		Adapter: aicapability.BailianSystemOneChoiceAdapter, UsageVersion: aicapability.BailianSystemOneChoiceUsageV1,
		ConnectionID: "uc-bbbbbbbb-bbbb-8bbb-bbbb-bbbbbbbbbbbb", CredentialVersion: "fixture-credential-reference",
		EndpointDigest: strings.Repeat("a", 64), Account: "fixture-payer", PriceID: "fixture-price", PriceVersion: "fixture-price-v1",
		ValidUntil: time.Now().Add(time.Hour),
	}
	cfg.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &priceDB, PlatformMaintainerOrganization: "org", StoreRouteChoiceApprovalTarget: target}
	cfg.ChannelCredentials = &ChannelCredentialsConfig{
		ManagementWriter: &channelWriter, ProtectionKeyID: "fixture-v1",
		ProtectionKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))),
	}
	require.NoError(t, cfg.validate())
	require.True(t, cfg.AIWorkbench.ConversationOnly)
	require.Nil(t, cfg.AIWorkbench.StoreRouteChoice)
	require.False(t, cfg.needsChannelSecrets())

	target.OrganizationID = "other"
	require.ErrorContains(t, cfg.validate(), "admitted Workbench organization")
}
