package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
)

// Keep profile admission at the original HTTP owner; the research owner
// interprets its own audited discovery and local-only result.
func localGoalDiscovery(p CommerceGoalProfile, run agent.Record) (string, bool) {
	if !configuredCommerceProfile(p) {
		return "", false
	}
	return goalread.LocalDiscoveryResult(run)
}
