// Package providerpreset describes proposed fixed-origin provider presets.
// Descriptors support local credential storage only; they confer no model
// qualification or authority to send a request.
// A match proves the descriptor only; it never proves account readiness.
package providerpreset

import "slices"

// Profile identifies a versioned API endpoint. It does not identify the model
// publisher: even a branded service can serve third-party models. Resolve
// the publisher, actual upstream and supplier account separately.
type Profile struct {
	Currency       string
	BillingService string
	Origin         string
	BasePath       string
	InferencePath  string
	Protocol       string
	Region         string
	Documentation  string
	Broker         bool
}

// InferenceMethod is the documented method for these synchronous text API
// candidates. No inference or directory request is implemented here.
const InferenceMethod = "POST"

var candidates = map[string]Profile{
	"deepseek-official-chat-v1": {
		BillingService: "deepseek", Region: "official",
		Origin: "https://api.deepseek.com", InferencePath: "/chat/completions", Protocol: "openai-compatible",
		Documentation: "https://api-docs.deepseek.com/api/create-chat-completion/",
	},
	"anthropic-official-messages-v1": {
		BillingService: "anthropic", Region: "official",
		Origin: "https://api.anthropic.com", InferencePath: "/v1/messages", Protocol: "claude-native",
		Documentation: "https://platform.claude.com/docs/en/api/messages/create",
	},
	"google-gemini-content-v1": {
		BillingService: "google", Region: "official",
		Origin: "https://generativelanguage.googleapis.com", InferencePath: "/v1beta/models/{model}:generateContent", Protocol: "google-generate-content",
		Documentation: "https://aistudio.google.com/api-reference/generate-content",
	},
	"ark-beijing-chat-v1": {
		BillingService: "volcengine", Region: "cn-beijing",
		Origin: "https://ark.cn-beijing.volces.com", BasePath: "/api/v3", InferencePath: "/api/v3/chat/completions", Protocol: "openai-compatible",
		Documentation: "https://docs.volcengine.com/docs/ark/chat-api",
	},
	"moonshot-cn-chat-v1": {
		BillingService: "moonshot", Region: "cn",
		Origin: "https://api.moonshot.cn", BasePath: "/v1", InferencePath: "/v1/chat/completions", Protocol: "openai-compatible",
		Documentation: "https://platform.kimi.com/docs/get-api-key",
	},
	"zhipu-cn-chat-v1": {
		BillingService: "zhipu", Region: "cn",
		Origin: "https://open.bigmodel.cn", BasePath: "/api/paas/v4", InferencePath: "/api/paas/v4/chat/completions", Protocol: "openai-compatible",
		Documentation: "https://docs.bigmodel.cn/cn/guide/start/quick-start.md",
	},
	"minimax-cn-chat-v1": {
		BillingService: "minimax", Region: "cn",
		Origin: "https://api.minimax.cn", BasePath: "/v1", InferencePath: "/v1/chat/completions", Protocol: "openai-compatible",
		Documentation: "https://platform.minimax.cn/docs/api-reference/text-openai-api",
	},
	"siliconflow-cn-chat-v1": {
		BillingService: "siliconflow", Region: "cn", Broker: true,
		Origin: "https://api.siliconflow.cn", BasePath: "/v1", InferencePath: "/v1/chat/completions", Protocol: "openai-compatible",
		Documentation: "https://docs.siliconflow.cn/docs/api/chat-completions-post",
	},
	"openrouter-chat-v1": {
		BillingService: "openrouter", Region: "global", Broker: true,
		Origin: "https://openrouter.ai", BasePath: "/api/v1", InferencePath: "/api/v1/chat/completions", Protocol: "openai-compatible",
		Documentation: "https://openrouter.ai/docs/api/api-reference/chat/send-chat-completion-request",
	},
}

// BaseURL returns the immutable base stored in the credential domain. The
// concrete request path and method still require independent wire validation.
func (p Profile) BaseURL() string { return p.Origin + p.BasePath }

// Templates returns the canonical, ordered, fixed candidate list for the
// explicit schema owner. It does not list any configured or qualified model.
func Templates() []string {
	ids := make([]string, 0, len(candidates))
	for id := range candidates {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Lookup returns a copy of the candidate metadata. A missing version must
// never be mapped to a different template or to the OpenAI Mini fallback.
func Lookup(template string) (Profile, bool) {
	p, ok := candidates[template]
	return p, ok
}

// Matches compares server-controlled, canonical profile descriptors. It does
// not accept aliases, runtime URL overrides, or a third-party redirect target.
// It must not replace validation of the concrete transmitted method and path.
func Matches(template, origin, method, path, protocol, region string) bool {
	p, ok := Lookup(template)
	return ok && method == InferenceMethod && p.Origin == origin && p.InferencePath == path && p.Protocol == protocol && p.Region == region
}
