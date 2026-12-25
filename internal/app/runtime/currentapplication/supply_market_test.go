package currentapplication

import (
	"encoding/base64"
	"github.com/stretchr/testify/require"
	"net/http"
	"testing"
)

func TestSupplyMarketConfigurationRequiresCurrentOwners(t *testing.T) {
	c := supplyRuntimeConfig(t)
	c.SupplyMarket = &SupplyMarketConfig{Storage: KnowledgeStorageConfig{Region: "local", Bucket: "private-qualifications", AccessKeyID: "fixture", SecretAccessKey: "fixture", Mode: "aws", Endpoint: "http://127.0.0.1:9000"}}
	require.NoError(t, c.validateSupplyMarket())
	c.ProductCollections = false
	require.Error(t, c.validateSupplyMarket())
	c.ProductCollections = true
	c.SupplyMarket.Storage.Mode = ""
	require.Error(t, c.validateSupplyMarket())
}

func TestPODAssetsStaySeparateFromAgentCustomization(t *testing.T) {
	c := supplyRuntimeConfig(t)
	c.SupplyMarket = &SupplyMarketConfig{Storage: KnowledgeStorageConfig{Region: "local", Bucket: "private", AccessKeyID: "fixture", SecretAccessKey: "fixture", Mode: "aws"}}
	c.POD = &PODConfig{AssetDatabase: c.SupplyChain.AssetDatabase, TemporalAddress: c.SupplyChain.TemporalAddress, TemporalNamespace: "default", CredentialFile: writeManifest(t, `{}`), OSSHosts: []string{"fixture.oss-cn-hangzhou.aliyuncs.com"}}
	c.AgentCustomizationDatabase = &DatabaseConfig{Host: c.POD.AssetDatabase.Host, Port: c.POD.AssetDatabase.Port, Database: c.POD.AssetDatabase.Database, User: "agent_customization_runtime", Password: "fixture", MaxConnections: 2}
	require.Error(t, c.validateSupplyMarket(), "POD cannot open another current owner's database")
}

func TestPODAssetsStaySeparateFromReportCenter(t *testing.T) {
	c := supplyRuntimeConfig(t)
	c.SupplyMarket = &SupplyMarketConfig{Storage: KnowledgeStorageConfig{Region: "local", Bucket: "private", AccessKeyID: "fixture", SecretAccessKey: "fixture", Mode: "aws"}}
	c.POD = &PODConfig{AssetDatabase: c.SupplyChain.AssetDatabase, TemporalAddress: c.SupplyChain.TemporalAddress, TemporalNamespace: "default", CredentialFile: writeManifest(t, `{}`), OSSHosts: []string{"fixture.oss-cn-hangzhou.aliyuncs.com"}}
	c.ReportCenter = &ReportCenterConfig{Database: c.POD.AssetDatabase}
	c.ReportCenter.Database.User = "report_center_runtime"
	require.Error(t, c.validateSupplyMarket(), "POD cannot open the report owner's database")
}

func TestPODCatalogConfigurationIndependentOfSDSAndUsesDedicatedProtection(t *testing.T) {
	c := supplyRuntimeConfig(t)
	c.POD = nil
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	c.SupplyMarket = &SupplyMarketConfig{Storage: KnowledgeStorageConfig{Region: "local", Bucket: "private", AccessKeyID: "fixture", SecretAccessKey: "fixture", Mode: "aws"}, CatalogCredentials: &PODCatalogProtectionConfig{KeyID: "pod-catalog-fixture", Key: key}}
	require.NoError(t, c.validateSupplyMarket())
	c.ChannelCredentials = &ChannelCredentialsConfig{ProtectionKeyID: "other-key", ProtectionKey: key}
	require.Error(t, c.validateSupplyMarket(), "do not reuse AI protection material")
	c.ChannelCredentials = nil
	c.SupplyMarket.CatalogCredentials.KeyID = "ordinary-key"
	require.Error(t, c.validateSupplyMarket())
	require.Nil(t, PODCatalogTransport(false))
	tr, ok := PODCatalogTransport(true).(*http.Transport)
	require.True(t, ok)
	require.True(t, tr.DisableKeepAlives)
	require.False(t, tr.ForceAttemptHTTP2)
	require.Empty(t, tr.TLSNextProto)
	require.Nil(t, tr.Proxy)
	require.False(t, tr.TLSClientConfig.InsecureSkipVerify)
}
