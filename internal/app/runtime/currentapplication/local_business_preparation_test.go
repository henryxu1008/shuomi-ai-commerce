package currentapplication

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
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
	c.ChannelCredentials = &ChannelCredentialsConfig{ManagementWriter: ptrLocalBusinessDB(db("product_agent", "title_credential_writer", 2)), ProtectionKeyID: "local-channel-v1"}
	c.NativeModelOwnerCredentials = true
	c.ModelRoutePricing.Writer.Password, c.ChannelCredentials.ManagementWriter.Password = "", ""
	path := nativeModelOwnerFixture(t)
	require.NoError(t, c.loadNativeModelOwnerCredentials(path))
	require.NotEmpty(t, c.ModelRoutePricing.Writer.Password)
	require.NotEmpty(t, c.ChannelCredentials.ManagementWriter.Password)
	require.Equal(t, DatabaseConfig{}, c.ChannelCredentials.Reader, "the dormant credential reader is not a serving management secret")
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

func TestOwnedCommerceActionConfigurationRequiresExistingOwnerWithoutExecution(t *testing.T) {
	db := func(user string, max int) DatabaseConfig {
		return DatabaseConfig{Host: "127.0.0.1", Port: 5433, Database: "product_agent", User: user, Password: "synthetic", MaxConnections: max}
	}
	c := &Config{Identity: IdentityConfig{ProjectID: "fixture-project"},
		ProductAgent:       &ProductAgentConfig{Database: db("product_agent_runtime", 4)},
		ModelRoutePricing:  &ModelRoutePricingConfig{Writer: ptrLocalBusinessDB(db("model_route_config_writer", 2)), PlatformMaintainerOrganization: "fixture-maintainer", OwnedCommerceActionTests: true},
		ChannelCredentials: &ChannelCredentialsConfig{ManagementWriter: ptrLocalBusinessDB(db("title_credential_writer", 2)), ProtectionKeyID: "fixture-v1", ProtectionKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))}}
	_, err := c.modelRouteDefinitions()
	require.Error(t, err, "management-only preparation cannot read the credential")
	c.ChannelCredentials.Reader = db("ai_channel_secret_reader", 2)
	defs, err := c.modelRouteDefinitions()
	require.NoError(t, err)
	require.Empty(t, defs, "the test owner does not require or produce a model execution definition")
	require.False(t, c.needsChannelSecrets(), "ordinary execution is not enabled by the test owner")
	require.True(t, c.hasOwnedCommerceActionTests())
	c.ChannelCredentials.Reader.User = "product_agent_runtime"
	_, err = c.modelRouteDefinitions()
	require.Error(t, err)
	c.ChannelCredentials.Reader = db("ai_channel_secret_reader", 2)
	c.Identity.ProjectID = ""
	_, err = c.modelRouteDefinitions()
	require.Error(t, err)
}

func nativeModelOwnerFixture(t *testing.T) string {
	t.Helper()
	return nativeModelOwnerFixtureWithReader(t, false)
}

func nativeModelOwnerFixtureWithReader(t *testing.T, withReader bool) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	path := filepath.Join(root, "credentials.json")
	values := map[string]string{"routeWriterPassword": strings.Repeat("a", 48), "credentialWriterPassword": strings.Repeat("b", 48), "protectionKey": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))}
	if withReader {
		values["secretReaderPassword"] = strings.Repeat("c", 48)
	}
	data, err := json.Marshal(values)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0600))
	privatizeSyntheticTestFile(t, path)
	return path
}

func TestNativeModelOwnerBundleRejectsInvalidOrUnrelatedSecrets(t *testing.T) {
	_, err := DecodeConfigDocument([]byte(`{"nativeModelOwnerCredentials":"/unrelated/file"}`))
	require.Error(t, err, "manifest may only opt into the fixed private mount, never provide a path")
	_, err = DecodeConfigDocument([]byte(`{"nativeModelOwnerCredentials":true,"nativeModelOwnerCredentialsPath":"/unrelated/file"}`))
	require.Error(t, err)
	config := func() *Config {
		return &Config{NativeModelOwnerCredentials: true, ModelRoutePricing: &ModelRoutePricingConfig{Writer: &DatabaseConfig{User: "model_route_config_writer"}}, ChannelCredentials: &ChannelCredentialsConfig{ManagementWriter: &DatabaseConfig{User: "title_credential_writer"}, ProtectionKeyID: "local-channel-v1"}}
	}
	check := func(t *testing.T, c *Config, path string) {
		t.Helper()
		before := *c.ChannelCredentials
		writer := *c.ModelRoutePricing.Writer
		management := *c.ChannelCredentials.ManagementWriter
		require.EqualError(t, c.loadNativeModelOwnerCredentials(path), "native model owner credentials unavailable or invalid")
		require.Equal(t, writer, *c.ModelRoutePricing.Writer)
		require.Equal(t, management, *c.ChannelCredentials.ManagementWriter)
		require.Equal(t, before, *c.ChannelCredentials)
	}
	path := nativeModelOwnerFixture(t)
	valid, err := os.ReadFile(path)
	require.NoError(t, err)
	t.Run("missing", func(t *testing.T) { check(t, config(), filepath.Join(filepath.Dir(path), "missing.json")) })
	t.Run("directory", func(t *testing.T) { check(t, config(), filepath.Dir(path)) })
	t.Run("symlink", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "redirect.json")
		if err := os.Symlink(path, link); err != nil {
			t.Skip("OS does not permit creating a synthetic symlink")
		}
		check(t, config(), link)
	})
	for name, mutate := range map[string]func(*Config){
		"embedded-secret": func(c *Config) { c.ChannelCredentials.ProtectionKey = "legacy-inline-secret" },
		"wrong-owner":     func(c *Config) { c.ModelRoutePricing.Writer.User = "other_writer" },
		"dormant-reader":  func(c *Config) { c.ChannelCredentials.Reader.User = "ai_channel_secret_reader" },
	} {
		t.Run(name, func(t *testing.T) { c := config(); mutate(c); check(t, c, path) })
	}
	for name, value := range map[string]string{
		"missing-value":     `{}`,
		"unrelated-field":   strings.TrimSuffix(string(valid), "}") + `,"sourceAccountDatabase":"synthetic"}`,
		"duplicate-field":   strings.TrimSuffix(string(valid), "}") + `,"routeWriterPassword":"synthetic"}`,
		"bad-key":           strings.Replace(string(valid), base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32))), "invalid", 1),
		"bad-type":          strings.Replace(string(valid), `"`+strings.Repeat("a", 48)+`"`, "1", 1),
		"trailing-document": string(valid) + `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			bad := nativeModelOwnerFixture(t)
			require.NoError(t, os.WriteFile(bad, []byte(value), 0600))
			check(t, config(), bad)
		})
	}
	// Existing non-native environments need neither the new volume nor any
	// replacement of the original configured secret fields.
	legacy := config()
	legacy.NativeModelOwnerCredentials = false
	legacy.ChannelCredentials.ProtectionKey = "original-inline-secret"
	require.NoError(t, legacy.loadNativeModelOwnerCredentials(filepath.Join(filepath.Dir(path), "missing.json")))
	require.Equal(t, "original-inline-secret", legacy.ChannelCredentials.ProtectionKey)
}

func TestNativeV3ModelTestReaderRequiresExactPrivateBundle(t *testing.T) {
	db := func(role string, max int) DatabaseConfig {
		return DatabaseConfig{Host: "127.0.0.1", Port: 5433, Database: "product_agent", User: role, MaxConnections: max}
	}
	config := func() *Config {
		return &Config{NativeModelOwnerCredentials: true, Identity: IdentityConfig{ProjectID: "fixture-project"},
			ProductAgent:       &ProductAgentConfig{Database: db("product_agent_runtime", 4)},
			ModelRoutePricing:  &ModelRoutePricingConfig{Writer: ptrLocalBusinessDB(db("model_route_config_writer", 2)), PlatformMaintainerOrganization: "fixture-maintainer", OwnedCommerceActionTests: true},
			ChannelCredentials: &ChannelCredentialsConfig{Reader: db("ai_channel_secret_reader", 2), ManagementWriter: ptrLocalBusinessDB(db("title_credential_writer", 2)), ProtectionKeyID: "local-channel-v1"}}
	}
	v3 := nativeModelOwnerFixtureWithReader(t, true)
	ok := config()
	require.NoError(t, ok.loadNativeModelOwnerCredentials(v3))
	require.Equal(t, strings.Repeat("c", 48), ok.ChannelCredentials.Reader.Password)
	require.NoError(t, ok.validateChannelSecretReader())
	require.False(t, ok.needsChannelSecrets(), "reader for test owner does not enable ordinary execution")
	defs, err := ok.modelRouteDefinitions()
	require.NoError(t, err)
	require.Empty(t, defs)
	check := func(t *testing.T, c *Config, path string) {
		t.Helper()
		before := *c.ChannelCredentials
		writer, management := *c.ModelRoutePricing.Writer, *c.ChannelCredentials.ManagementWriter
		require.EqualError(t, c.loadNativeModelOwnerCredentials(path), "native model owner credentials unavailable or invalid")
		require.Equal(t, before, *c.ChannelCredentials)
		require.Equal(t, writer, *c.ModelRoutePricing.Writer)
		require.Equal(t, management, *c.ChannelCredentials.ManagementWriter)
	}
	for name, mutate := range map[string]func(*Config){
		"not-test-owner":     func(c *Config) { c.ModelRoutePricing.OwnedCommerceActionTests = false },
		"wrong-role":         func(c *Config) { c.ChannelCredentials.Reader.User = "product_agent_runtime" },
		"wrong-target":       func(c *Config) { c.ChannelCredentials.Reader.Database = "product_acquisition" },
		"wrong-port":         func(c *Config) { c.ChannelCredentials.Reader.Port++ },
		"non-loopback":       func(c *Config) { c.ChannelCredentials.Reader.Host = "192.0.2.1" },
		"unexpected-limit":   func(c *Config) { c.ChannelCredentials.Reader.MaxConnections = 3 },
		"missing-reader":     func(c *Config) { c.ChannelCredentials.Reader = DatabaseConfig{} },
		"inline-reader":      func(c *Config) { c.ChannelCredentials.Reader.Password = "synthetic" },
		"business-execution": func(c *Config) { c.ProductAgent.Enabled = true },
		"no-run-owner":       func(c *Config) { c.ProductAgent = nil },
	} {
		t.Run(name, func(t *testing.T) { c := config(); mutate(c); check(t, c, v3) })
	}
	t.Run("v2-bundle", func(t *testing.T) { check(t, config(), nativeModelOwnerFixture(t)) })
	t.Run("v3-bundle-with-v2-manifest", func(t *testing.T) {
		c := config()
		c.ChannelCredentials.Reader = DatabaseConfig{}
		c.ModelRoutePricing.OwnedCommerceActionTests = false
		check(t, c, v3)
	})
	valid, err := os.ReadFile(v3)
	require.NoError(t, err)
	for name, value := range map[string]string{
		"malformed-reader": strings.Replace(string(valid), strings.Repeat("c", 48), "bad", 1),
		"unrelated-reader": strings.Replace(string(valid), "secretReaderPassword", "unrelatedReaderPassword", 1),
		"duplicate-reader": strings.TrimSuffix(string(valid), "}") + `,"secretReaderPassword":"synthetic"}`,
	} {
		t.Run(name, func(t *testing.T) {
			bad := nativeModelOwnerFixtureWithReader(t, true)
			require.NoError(t, os.WriteFile(bad, []byte(value), 0600))
			check(t, config(), bad)
		})
	}
}

// No static model/deployment evidence or old consumer is configured on a fresh
// dynamic-native Chat. Its only execution credential is the existing v3 reader.
func TestFreshNativeDynamicCommerceGoalIsOnlyConsumer(t *testing.T) {
	fresh := func() *Config {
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
		c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: ptrLocalBusinessDB(db("product_agent", "model_route_config_writer", 2)), PlatformMaintainerOrganization: "local-bootstrap-org", OwnedCommerceActionTests: true}
		c.ChannelCredentials = &ChannelCredentialsConfig{Reader: db("product_agent", "ai_channel_secret_reader", 2), ManagementWriter: ptrLocalBusinessDB(db("product_agent", "title_credential_writer", 2)), ProtectionKeyID: "local-channel-v1"}
		c.NativeModelOwnerCredentials = true
		c.ModelRoutePricing.Writer.Password, c.ChannelCredentials.ManagementWriter.Password, c.ChannelCredentials.Reader.Password = "", "", ""
		c.AIWorkbench = &AIWorkbenchConfig{Enabled: true, ConversationOnly: true, DynamicCommerceGoal: true, AllowedOrganizationIDs: []string{"local-bootstrap-org", "other-eligible-org"}, Database: db("product_agent", "ai_workbench_runtime", 4)}
		return c
	}
	bundle := nativeModelOwnerFixtureWithReader(t, true)
	ok := fresh()
	require.True(t, ok.nativeDynamicCommerceGoalShape())
	require.NoError(t, ok.loadNativeModelOwnerCredentials(bundle))
	require.NoError(t, ok.validate())
	require.True(t, ok.needsChannelSecrets())
	defs, err := ok.modelRouteDefinitions()
	require.NoError(t, err)
	require.Empty(t, defs)
	require.False(t, ok.ProductAgent.Enabled)
	require.Empty(t, ok.AIWorkbench.PlainReplyOrganizationID)
	require.False(t, ok.AIWorkbench.ContentTasks)
	require.Nil(t, ok.ModelRoutePricing.AutomaticFX)
	// The environment-supplied legacy Mini activation is loaded after the bundle; final validation must still reject the additional paid consumer.
	ok.ModelRoutePricing.fixedMini = &qualified.FixedMiniActivation{}
	require.Error(t, ok.AIWorkbench.validate(ok))
	ok.ModelRoutePricing.fixedMini = nil
	for name, mutate := range map[string]func(*Config){
		"old-product-agent":  func(c *Config) { c.ProductAgent.Enabled = true },
		"ordinary":           func(c *Config) { c.AIWorkbench.PlainReplyOrganizationID = "local-bootstrap-org" },
		"content":            func(c *Config) { c.AIWorkbench.ContentTasks = true },
		"old-execution-mode": func(c *Config) { c.AIWorkbench.ConversationOnly = false },
		"old-approval":       func(c *Config) { c.AIWorkbench.CommerceDecision = &aiworkbench.CommerceGoalDeployment{} },
		"missing-research":   func(c *Config) { c.MarketResearch = nil },
		"missing-project":    func(c *Config) { c.ProjectCenter = nil },
		"missing-commercial": func(c *Config) { c.CommercialOwnerDatabase = nil },
		"v2-only":            func(c *Config) { c.ModelRoutePricing.OwnedCommerceActionTests = false },
		"reader-role":        func(c *Config) { c.ChannelCredentials.Reader.User = "product_agent_runtime" },
		"reader-inline":      func(c *Config) { c.ChannelCredentials.Reader.Password = "synthetic" },
		"reader-db":          func(c *Config) { c.ChannelCredentials.Reader.Database = "ai_projects" },
		"chat-alias-role":    func(c *Config) { c.AIWorkbench.Database.User = "product_agent_runtime" },
		"other-egress":       func(c *Config) { c.AIWorkbench.PublicWebSearch = true },
	} {
		t.Run(name, func(t *testing.T) {
			c := fresh()
			mutate(c)
			require.Error(t, c.loadNativeModelOwnerCredentials(bundle))
		})
	}
	require.Error(t, fresh().loadNativeModelOwnerCredentials(nativeModelOwnerFixture(t)))
	legacy := fresh()
	legacy.AIWorkbench.DynamicCommerceGoal = false
	require.NoError(t, legacy.loadNativeModelOwnerCredentials(bundle))
	require.False(t, legacy.needsChannelSecrets())
}

func TestRetainedFullDynamicCommerceKeepsExistingOwners(t *testing.T) {
	fixture := func() *Config {
		c := contentTasksConfig(t)
		c.ProductAgent.ContentImageConfigurationOnly = true
		c.AIWorkbench.DynamicCommerceGoal = true
		c.ProjectCenter = &ProjectCenterConfig{}
		c.MarketResearch = &ResearchConfig{}
		writer := c.ProductAgent.Database
		writer.User, writer.MaxConnections = "model_route_config_writer", 2
		c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer, OwnedCommerceActionTests: true}
		cc, _ := channelProvisionFixture()
		c.ChannelCredentials = cc.ChannelCredentials
		m, r := c.ProductAgent.Database, c.ProductAgent.Database
		m.User, m.MaxConnections = "title_credential_writer", 2
		r.User, r.MaxConnections = "ai_channel_secret_reader", 2
		c.ChannelCredentials.ManagementWriter, c.ChannelCredentials.Reader = &m, r
		return c
	}
	c := fixture()
	require.True(t, c.retainedFullCommerceGoalShape())
	require.False(t, c.nativeDynamicCommerceGoalShape())
	require.NoError(t, c.AIWorkbench.validate(c))
	require.True(t, c.ProductAgent.Enabled)
	require.True(t, c.AIWorkbench.ContentTasks)
	require.NotEmpty(t, c.AIWorkbench.PlanningTextPolicies)
	t.Run("same organizations in a different order", func(t *testing.T) {
		multi := fixture()
		addContentOrganization(multi, "org-b")
		require.True(t, multi.retainedFullCommerceGoalShape())
		require.False(t, multi.nativeDynamicCommerceGoalShape())
		require.NoError(t, multi.AIWorkbench.validate(multi))
		multi.ProductAgent.AllowedOrganizationIDs = []string{"org-b", "org-b"}
		require.False(t, multi.retainedFullCommerceGoalShape())
	})
	for name, change := range map[string]func(*Config){
		"native bundle":         func(c *Config) { c.NativeModelOwnerCredentials = true },
		"second org":            func(c *Config) { c.AIWorkbench.AllowedOrganizationIDs = []string{"org", "other"} },
		"other run database":    func(c *Config) { c.ProductAgent.Database.Database = "another" },
		"separate mode":         func(c *Config) { c.ProductAgent.Enabled = false },
		"old activation":        func(c *Config) { c.AIWorkbench.CommerceDecision = &aiworkbench.CommerceGoalDeployment{} },
		"missing qualification": func(c *Config) { c.ModelRoutePricing.OwnedCommerceActionTests = false },
		"wrong reader":          func(c *Config) { c.ChannelCredentials.Reader.User = "product_agent_runtime" },
		"missing research":      func(c *Config) { c.MarketResearch = nil },
	} {
		t.Run(name, func(t *testing.T) { bad := fixture(); change(bad); require.Error(t, bad.AIWorkbench.validate(bad)) })
	}
	c.AIWorkbench.DynamicCommerceGoal = false
	require.False(t, c.retainedFullCommerceGoalShape())
	require.NoError(t, c.AIWorkbench.validate(c))
}
