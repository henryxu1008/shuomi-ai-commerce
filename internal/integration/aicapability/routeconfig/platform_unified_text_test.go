package routeconfiguration

import (
	"testing"
	"time"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

func TestUnifiedScopeDoesNotAuthorizeForeignOrigins(t *testing.T) {
	now := time.Now()
	cfg := TextTestConfig{From: now.Add(-time.Hour), Until: now.Add(time.Hour), EnterpriseRates: true}
	for _, id := range append(providerpreset.Templates(), providerpreset.PlatformGRSaiTextSetup) {
		p, ok := providerpreset.PlatformTextProfile(id)
		if !ok {
			t.Fatal(id)
		}
		m := credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: "uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1", Provider: p.BillingService, Channel: id, Region: p.Region, BaseURL: p.BaseURL(), Enabled: true, KeyPresent: true, Revision: 1}
		cfg.UnifiedText = false
		if cfg.unifiedAccount(m.WithIdentity(), now) {
			t.Fatal("default open")
		}
		cfg.UnifiedText = true
		if !cfg.unifiedAccount(m.WithIdentity(), now) || cfg.unifiedAccount(m.WithIdentity(), cfg.Until) {
			t.Fatal(id)
		}
		bad := m
		bad.BaseURL += ".other"
		if cfg.unifiedAccount(bad.WithIdentity(), now) {
			t.Fatal("wrong origin")
		}
		bad = m
		bad.OrganizationID = "another"
		if cfg.unifiedAccount(bad.WithIdentity(), now) {
			t.Fatal("other owner")
		}
	}
}
