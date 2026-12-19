package providerpreset

import (
	"net/url"
	"testing"
)

func TestCanonicalProviderCohorts(t *testing.T) {
	type expected struct {
		service, origin, path, protocol, region string
		broker                                  bool
	}
	fixtures := map[string]expected{
		"deepseek-official-chat-v1":      {"deepseek", "https://api.deepseek.com", "/chat/completions", "openai-compatible", "official", false},
		"anthropic-official-messages-v1": {"anthropic", "https://api.anthropic.com", "/v1/messages", "claude-native", "official", false},
		"google-gemini-content-v1":       {"google", "https://generativelanguage.googleapis.com", "/v1beta/models/{model}:generateContent", "google-generate-content", "official", false},
		"ark-beijing-chat-v1":            {"volcengine", "https://ark.cn-beijing.volces.com", "/api/v3/chat/completions", "openai-compatible", "cn-beijing", false},
		"moonshot-cn-chat-v1":            {"moonshot", "https://api.moonshot.cn", "/v1/chat/completions", "openai-compatible", "cn", false},
		"zhipu-cn-chat-v1":               {"zhipu", "https://open.bigmodel.cn", "/api/paas/v4/chat/completions", "openai-compatible", "cn", false},
		"minimax-cn-chat-v1":             {"minimax", "https://api.minimax.cn", "/v1/chat/completions", "openai-compatible", "cn", false},
		"siliconflow-cn-chat-v1":         {"siliconflow", "https://api.siliconflow.cn", "/v1/chat/completions", "openai-compatible", "cn", true},
		"openrouter-chat-v1":             {"openrouter", "https://openrouter.ai", "/api/v1/chat/completions", "openai-compatible", "global", true},
	}
	if got := len(candidates); got != len(fixtures) {
		t.Fatalf("preset count: got %d want %d", got, len(fixtures))
	}
	for template, want := range fixtures {
		t.Run(template, func(t *testing.T) {
			p, ok := Lookup(template)
			if !ok || p.BillingService != want.service ||
				p.Origin != want.origin || p.InferencePath != want.path || p.Protocol != want.protocol ||
				p.Region != want.region || p.Broker != want.broker {
				t.Fatalf("wrong preset: %#v", p)
			}
			u, err := url.Parse(p.Origin)
			if err != nil || u.Scheme != "https" || u.Hostname() != u.Host || u.Path != "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
				t.Fatalf("noncanonical candidate origin: %q", p.Origin)
			}
			docs, err := url.Parse(p.Documentation)
			if err != nil || docs.Scheme != "https" || docs.Host == "" || docs.Path == "" || docs.Path == want.path {
				t.Fatalf("missing distinct vendor documentation: %q", p.Documentation)
			}

		})
	}
}

func TestMatchNeverSubstitutesOriginProtocolOrRegion(t *testing.T) {
	id := "ark-beijing-chat-v1"
	p, ok := Lookup(id)
	if !ok {
		t.Fatal("missing preset")
	}
	if Matches(id, p.Origin, "GET", p.InferencePath, p.Protocol, p.Region) {
		t.Fatal("wrong method")
	}
	if !Matches(id, p.Origin, "POST", p.InferencePath, p.Protocol, p.Region) {
		t.Fatal("exact trusted profile rejected")
	}
	for _, edited := range []struct{ label, template, origin, path, protocol, region string }{
		{"unknown", "generic-template", p.Origin, p.InferencePath, p.Protocol, p.Region},
		{"official API elsewhere", id, "https://ark.cn-shanghai.volces.com", p.InferencePath, p.Protocol, p.Region},
		{"wrong API root", id, p.Origin, "/v1/chat/completions", p.Protocol, p.Region},
		{"user override", id, "https://fixture.example", p.InferencePath, p.Protocol, p.Region},
		{"plain http", id, "http://ark.cn-beijing.volces.com", p.InferencePath, p.Protocol, p.Region},
		{"redirect not an approved origin", id, p.Origin + "/", p.InferencePath, p.Protocol, p.Region},
		{"user info", id, "https://user@ark.cn-beijing.volces.com", p.InferencePath, p.Protocol, p.Region},
		{"version alias", id, p.Origin, p.InferencePath, "openai-responses", p.Region},
		{"region label override", id, p.Origin, p.InferencePath, p.Protocol, "unknown"},
	} {
		t.Run(edited.label, func(t *testing.T) {
			if Matches(edited.template, edited.origin, "POST", edited.path, edited.protocol, edited.region) {
				t.Fatal("non-exact match")
			}
		})
	}
}

func TestBaseURLDoesNotStripProviderPrefix(t *testing.T) {
	want := map[string]string{"deepseek-official-chat-v1": "https://api.deepseek.com", "ark-beijing-chat-v1": "https://ark.cn-beijing.volces.com/api/v3", "zhipu-cn-chat-v1": "https://open.bigmodel.cn/api/paas/v4", "openrouter-chat-v1": "https://openrouter.ai/api/v1"}
	for id, base := range want {
		p, ok := Lookup(id)
		if !ok || p.BaseURL() != base {
			t.Errorf("%s base mismatch: %s", id, p.BaseURL())
		}
	}
}
