package routeconfiguration

import credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"

// PlatformAccountServices describes the controls this account can manage, not
// whether any service is ready. Publication, operational admission and pricing
// remain with their respective owners and are rechecked at choose/use time.
type PlatformAccountServices struct {
	Text   string `json:"text,omitempty"`
	Vision string `json:"vision,omitempty"`
	Images string `json:"images,omitempty"`
}

func platformAccountServices(c credential.ManagedConnection) PlatformAccountServices {
	if c.OrganizationID != credential.PlatformOwner || c.Registration == nil {
		return PlatformAccountServices{}
	}
	metadata := credential.Metadata{OrganizationID: c.OrganizationID, ConnectionID: c.ConnectionID, Provider: c.Provider, Channel: c.Channel, Account: c.Account, Region: c.Region, BaseURL: c.BaseURL, Revision: c.Revision, Enabled: c.Enabled, KeyPresent: c.KeyPresent}
	if !c.Registration.Matches(metadata.WithIdentity()) {
		return PlatformAccountServices{}
	}
	switch c.Registration.Template {
	case credential.OfficialMiniTemplate:
		return PlatformAccountServices{Text: "organizations", Vision: "platform-default", Images: "platform-default"}
	case credential.GRSaiResponsesTemplate, credential.BailianResponsesTemplate:
		return PlatformAccountServices{Text: "organizations", Vision: "platform-default"}
	case credential.OpenAIResponsesTemplate, credential.CompatibleMiniTemplate:
		return PlatformAccountServices{Text: "organizations"}
	case credential.PlatformGRSaiImageTemplate:
		return PlatformAccountServices{Images: "platform-option"}
	default:
		// In particular, a credential-only preset is not a service binding.
		return PlatformAccountServices{}
	}
}
