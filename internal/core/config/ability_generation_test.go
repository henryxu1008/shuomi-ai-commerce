package config

import "testing"

func TestMixedAbilityChargesDoNotChangeOwnedPayment(t *testing.T) {
	c := ImageAgentGenerationConfig{Enabled: true, UnitVersion: "provider-image-count-v1", OwnedOpenAIOrganization: "acme"}
	if !c.Configured() {
		t.Fatal("existing self-pay")
	}
	c.AbilityMaximumMicropoints = 70_000_000
	if !c.Configured() || c.MaximumMicropoints != 0 || c.PlatformDefaultProductImage || c.PlatformImageActualUsageDebit {
		t.Fatal("must not alter defaults")
	}
	c.AbilityMaximumMicropoints++
	if c.Configured() {
		t.Fatal("allowed excess ceiling")
	}
}
