package providerpreset

// PresetTextPolicy identifies the fixed structured text protocol, not an
// account grant. The credential owner and current test evidence are mandatory.
const PresetTextPolicy = "platform-text-preset-v1"

func PlatformTextProfile(template string) (Profile, bool) {
	p, ok := Lookup(template)
	if template == PlatformGRSaiTextSetup {
		return Profile{Origin: "https://grsaiapi.com", BasePath: "/v1", InferencePath: "/v1/chat/completions", BillingService: "grsai", Currency: "CNY", Region: "global", Protocol: "openai-compatible", Broker: true}, true
	}
	if !ok {
		return Profile{}, false
	}
	switch p.BillingService {
	case "anthropic", "google", "openrouter":
		p.Currency = "USD"
	case "deepseek", "volcengine", "moonshot", "zhipu", "minimax", "siliconflow":
		p.Currency = "CNY"
	default:
		return Profile{}, false
	}
	return p, true
}

// SupportsBoundedCommerce requires a fixed origin. OpenRouter additionally
// pins the approved publisher for the exact model in the wire adapter.
func (p Profile) SupportsBoundedCommerce() bool {
	return p.BillingService != "" && (!p.Broker || p.BillingService == "openrouter")
}

// SupportsVision describes only the supported request and usage protocol.
// Require an exact image-input tariff and a current test before admission.
// A broker needs an enforceable, attributable upstream on every request.
func (p Profile) SupportsVision() bool {
	return p.SupportsBoundedCommerce() && (p.Protocol == "openai-compatible" || p.Protocol == "claude-native" || p.Protocol == "google-generate-content")
}

func PlatformTextService(provider string) (Profile, bool) {
	if provider == "grsai" {
		return PlatformTextProfile(PlatformGRSaiTextSetup)
	}
	for id, p := range candidates {
		if p.BillingService == provider {
			return PlatformTextProfile(id)
		}
	}
	return Profile{}, false
}
