package channelcredential

import (
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// EnterpriseBailianInferenceBase derives the fixed compatible path from
// the exact registered Beijing workspace. It never accepts a caller origin.
func EnterpriseBailianInferenceBase(base string) string {
	if !ValidEnterpriseBailianCatalogBase(base) {
		return ""
	}
	return BailianResponsesBaseURL(strings.TrimSuffix(base, enterpriseBailianDirectoryBasePath))
}

func (m Metadata) currentOwnedCredential() bool {
	return ValidID(m.OrganizationID) && m.OrganizationID != PlatformOwner && IsRegisteredConnection(m.ConnectionID) && m.Enabled && m.KeyPresent && m.Revision > 0 && m.Revision < 1<<62 && m == m.WithIdentity()
}

// OwnedGRSaiImageAccount is the global image identity only. Neither the
// China product-image template nor a platform preset may borrow this path.
func (m Metadata) OwnedGRSaiImageAccount() bool {
	return m.Provider == "grsai" && m.Channel == GRSaiImageChannel && m.Region == "global" && m.BaseURL == ai.GRSaiProductImageBaseURL && m.currentOwnedCredential()
}

// OwnedTextAccount checks the identity only. Registration, organization
// admission and the operation-specific grant are checked separately.
func (m Metadata) OwnedTextAccount() bool {
	if !m.currentOwnedCredential() {
		return false
	}
	switch m.Channel {
	case OfficialOpenAIChannel:
		return m.BaseURL == OfficialOpenAIBaseURL && m.Provider == "openai" && m.Region == "global"
	case EnterpriseBailianCatalog:
		return m.EnterpriseBailianCatalogAccount()
	}
	if providerpreset.IsPlatformTextSetup(m.Channel) {
		return false
	}
	p, ok := providerpreset.PlatformTextProfile(m.Channel)
	return ok && p.BillingService == m.Provider && p.BaseURL() == m.BaseURL && p.Region == m.Region
}
