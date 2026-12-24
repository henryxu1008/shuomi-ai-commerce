package currentapplication

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// The fresh installer prepares the original owners, not an execution grant.
// Verify this same combination can be loaded with no model, price, or project.
func TestFreshLocalBusinessPreparationWithoutModelQualification(t *testing.T) {
	c := dataServicesRuntimeConfig(t)
	c.DataServices.ExecutionEnabled = false
	db := func(name, user string, max int) DatabaseConfig {
		return DatabaseConfig{Host: "127.0.0.1", Port: 5433, Database: name, User: user, Password: "synthetic", MaxConnections: max}
	}
	c.ProductAcquisitionDatabase = ptrLocalBusinessDB(db("product_acquisition", "source_acquisition_runtime", 4))
	c.DataServices.Database = db("product_acquisition", "data_services_runtime", 4)
	c.ProjectCenter = &ProjectCenterConfig{Database: db("ai_projects", "ai_projects_runtime", 4)}
	c.MarketResearch = &ResearchConfig{Database: db("product_acquisition", "product_research_runtime", 4)}
	c.ProductAgent = &ProductAgentConfig{Database: db("product_agent", "product_agent_runtime", 4), ReviewDatabase: db("product_acquisition", "product_review_runtime", 4)}
	c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: ptrLocalBusinessDB(db("product_agent", "model_route_config_writer", 2)), PlatformMaintainerOrganization: "local-bootstrap-org", PlatformTextSetupTemplates: []string{"platform-bailian-text-setup-v1", "platform-grsai-text-setup-v1"}}
	c.ChannelCredentials = &ChannelCredentialsConfig{Reader: db("product_agent", "ai_channel_secret_reader", 2), ManagementWriter: ptrLocalBusinessDB(db("product_agent", "title_credential_writer", 2)), ProtectionKeyID: "local-channel-v1", ProtectionKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))}
	c.AIWorkbench = &AIWorkbenchConfig{Enabled: true, ConversationOnly: true, AllowedOrganizationIDs: []string{"local-bootstrap-org"}, Database: db("product_agent", "ai_workbench_runtime", 4)}
	require.NoError(t, c.validate())
	defs, err := c.modelRouteDefinitions()
	require.NoError(t, err)
	require.Empty(t, defs)
	catalog, err := qualified.NewCatalog(defs)
	require.NoError(t, err)
	shared := &qualified.SharedCatalog{Catalog: catalog}
	require.Empty(t, shared.ModelOperations("local-bootstrap-org"))
	require.True(t, c.channelManagementEnabled())
	require.False(t, c.needsChannelSecrets())
	setup, err := c.platformTextSetupScopes()
	require.NoError(t, err)
	require.Len(t, setup, 2)
	var opens int
	secret, pool, err := openChannelCredentials(context.Background(), c, func(context.Context, DatabaseConfig) (*gorm.DB, error) {
		opens++
		return nil, nil
	})
	require.NoError(t, err)
	require.Nil(t, secret)
	require.Nil(t, pool)
	require.Zero(t, opens, "preparation must not open an execution secret reader")
	require.False(t, c.ProductAgent.Enabled)
	require.False(t, c.AIWorkbench.ContentTasks)
	require.Nil(t, c.AIWorkbench.CommerceDecision)
	require.Empty(t, c.ModelRoutePricing.CommerceDecisionEvidence)
	require.Nil(t, c.StoreCenter, "no store authorization is implied by model configuration")
	c.ProductAgent.Enabled = true
	require.Error(t, c.validate(), "creating a model owner does not qualify the execution consumer")
	c.ProductAgent.Enabled = false
	c.AIWorkbench.ConversationOnly = false
	c.AIWorkbench.ContentTasks = true
	c.AIWorkbench.CommerceDecision = &aiworkbench.CommerceGoalDeployment{}
	require.Error(t, c.validate(), "an empty commerce deployment cannot enable execution")
}

func ptrLocalBusinessDB(db DatabaseConfig) *DatabaseConfig { return &db }
