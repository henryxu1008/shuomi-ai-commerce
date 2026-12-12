package routeconfiguration

import (
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestBailianAcquisitionTitleApprovalIsExact(t *testing.T) {
	profile := aicapability.ModelProfile{
		ConnectionID: "connection", CredentialVersion: "credential", AdapterPolicyVersion: "native-title",
		EndpointIdentityDigest: "endpoint", CostPricingVersion: "price-version",
	}
	approval := d.BailianAcquisitionTitleApproval{
		Enabled: true, OrganizationID: "org", Operation: aicapability.OperationProductContentDecision,
		ContextKind: "acquisition", TargetLanguage: "en-US", TitleOnly: true, Profile: profile, PriceID: "price",
		Policy: aicapability.SharedPlatformSendPolicy{Account: "payer", Window: time.Hour, ActualLimitMicropoints: 1000, MaxInFlight: 1},
	}
	require.True(t, matchesBailianAcquisitionTitleApproval(&approval, "org", profile))
	require.False(t, matchesBailianAcquisitionTitleApproval(nil, "org", profile))
	require.False(t, matchesBailianAcquisitionTitleApproval(&approval, "other", profile))
	for name, mutate := range map[string]func(*d.BailianAcquisitionTitleApproval){
		"disabled":        func(a *d.BailianAcquisitionTitleApproval) { a.Enabled = false },
		"choice":          func(a *d.BailianAcquisitionTitleApproval) { a.Operation = aicapability.OperationAIWorkbenchStoreRoute },
		"generic":         func(a *d.BailianAcquisitionTitleApproval) { a.ContextKind = "" },
		"language":        func(a *d.BailianAcquisitionTitleApproval) { a.TargetLanguage = "zh-CN" },
		"multiple fields": func(a *d.BailianAcquisitionTitleApproval) { a.TitleOnly = false },
		"credential":      func(a *d.BailianAcquisitionTitleApproval) { a.Profile.CredentialVersion = "wrong" },
		"endpoint":        func(a *d.BailianAcquisitionTitleApproval) { a.Profile.EndpointIdentityDigest = "wrong" },
		"pricing":         func(a *d.BailianAcquisitionTitleApproval) { a.Profile.CostPricingVersion = "new-pricing" },
		"missing payer":   func(a *d.BailianAcquisitionTitleApproval) { a.Policy.Account = "" },
		"parallel payer":  func(a *d.BailianAcquisitionTitleApproval) { a.Policy.MaxInFlight = 2 },
	} {
		t.Run(name, func(t *testing.T) {
			changed := approval
			mutate(&changed)
			require.False(t, matchesBailianAcquisitionTitleApproval(&changed, "org", profile))
		})
	}
}
