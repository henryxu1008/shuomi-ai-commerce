package currentapplication

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestOneClickMiniEnvironment(t *testing.T) {
	cfg := &Config{ModelRoutePricing: &ModelRoutePricingConfig{PlatformMaintainerOrganization: "org"}, Identity: IdentityConfig{ProjectID: "project"}}
	require.NoError(t, cfg.applyFixedMiniEnvironment(""))
	require.False(t, cfg.hasFixedMini())
	const valid = `{"Operator":{"Organization":"org","Project":"project","Actor":"actor","Member":"member"},"ConnectionID":"uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1","CredentialRevision":2,"PriceID":"price","PriceVersion":"v1","ValidFrom":"2026-12-19T00:00:00Z","ValidUntil":"2026-12-19T10:00:00Z","PriceFence":{"NamespaceOID":1,"ViewOID":2,"FunctionOID":3,"CurrentOID":4,"RevisionsOID":5,"SchemaOwnerOID":6,"FunctionOwnerOID":7,"PriceOwnerOID":8,"RuntimeOID":9}}`
	for _, suffix := range []string{`,"priceVersion":"x"}`, `,"Rate":0}`, `,"PriceID":"x"}`, `,"Endpoint":"https://example.invalid"}`} {
		require.Error(t, cfg.applyFixedMiniEnvironment(valid[:len(valid)-1]+suffix))
		require.False(t, cfg.hasFixedMini())
	}
	require.NoError(t, cfg.applyFixedMiniEnvironment(valid))
	require.True(t, cfg.hasFixedMini())
	cfg.Identity.ProjectID = "other"
	require.Error(t, cfg.applyFixedMiniEnvironment(valid))
}
