package einomodel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"unicode/utf8"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// Only a fixed, single-provider protocol is admitted. An aggregator's
// public model listing alone does not bind the upstream for a paid call.
func validPresetAdapter(adapter AdapterKind, provider, model string) bool {
	p, ok := providerpreset.PlatformTextService(provider)
	return ok && p.Protocol == string(adapter) && ai.ValidRegisteredPlatformTextModel(model) &&
		(adapter != AdapterGoogleGenerateContent || validGeminiModelID(model)) && (!p.Broker || provider == "openrouter" && presetRouterOwner(model) != "")
}

func presetEndpoint(p providerpreset.Profile, model string) string {
	return p.Origin + strings.Replace(p.InferencePath, "{model}", model, 1)
}

func presetRouterOwner(model string) string {
	owner, id, ok := strings.Cut(model, "/")
	if !ok || id == "" || !validGeminiModelID(owner) || strings.ToLower(owner) != owner || strings.ContainsAny(id, "/:") {
		return ""
	}
	return owner
}
func presetChatFields(provider, model string) map[string]any {
	switch provider {
	case "openrouter":
		owner := presetRouterOwner(model)
		return map[string]any{"provider": map[string]any{"order": []string{owner}, "only": []string{owner}, "allow_fallbacks": false, "require_parameters": true}}
	case "deepseek":
		return map[string]any{"thinking": map[string]string{"type": "disabled"}}
	}
	return nil
}

// The diagnostic and the SDK handoff use the same exact text projection.
// Structured tasks instruct the model to produce one JSON object. No tool,
// schema, file or streaming options are available to this protocol.
func presetTextBody(p providerpreset.Profile, model string, n int, messages []ai.PlainReplyMessage) []byte {
	if len(messages) < 2 {
		return nil
	}
	body := map[string]any{"model": model, "max_tokens": n}
	switch AdapterKind(p.Protocol) {
	case AdapterOpenAICompatible:
		body["messages"] = messages
		for k, v := range presetChatFields(p.BillingService, model) {
			body[k] = v
		}
	case AdapterClaudeNative:
		blocks := func(s string) []map[string]string { return []map[string]string{{"type": "text", "text": s}} }
		body["system"] = blocks(messages[0].Content)
		var turns []map[string]any
		for _, m := range messages[1:] {
			turns = append(turns, map[string]any{"role": m.Role, "content": blocks(m.Content)})
		}
		body["messages"] = turns
	case AdapterGoogleGenerateContent:
		content := func(role, s string) map[string]any {
			return map[string]any{"role": role, "parts": []map[string]string{{"text": s}}}
		}
		var turns []map[string]any
		for _, m := range messages[1:] {
			role := m.Role
			if role == "assistant" {
				role = "model"
			}
			turns = append(turns, content(role, m.Content))
		}
		body = map[string]any{"systemInstruction": content("system", messages[0].Content), "contents": turns, "generationConfig": map[string]any{"maxOutputTokens": n, "responseModalities": []string{"TEXT"}}}
	default:
		return nil
	}
	b, _ := json.Marshal(body)
	return b
}

func NewPresetTextTestWire(template, base, model string, output int) (PlatformTestWire, bool) {
	p, ok := providerpreset.PlatformTextProfile(template)
	if !ok || p.BaseURL() != base || output < 16 || output > 192 || !validPresetAdapter(AdapterKind(p.Protocol), p.BillingService, model) {
		return PlatformTestWire{}, false
	}
	body := presetTextBody(p, model, output, []ai.PlainReplyMessage{{Role: "system", Content: "Return only a JSON object. Do not use tools."}, {Role: "user", Content: "Please reply with {\"reply\":\"OK\"}."}})
	if len(body) == 0 || len(body) > 1024 {
		return PlatformTestWire{}, false
	}
	digest := sha256.Sum256(append([]byte(providerpreset.PresetTextPolicy+"\x00"+template+"\x00"+presetEndpoint(p, model)+"\x00"), body...))
	return PlatformTestWire{wire: OpenAITextProbeWire{model: model, output: output, plain: true, preset: template, body: body, digest: hex.EncodeToString(digest[:]), fixedVersion: ai.TextTestVersion}}, true
}

func validPresetPath(r *http.Request, c GuardConfig) bool {
	p, ok := providerpreset.PlatformTextService(c.ProviderID)
	if !ok || r.URL.String() != presetEndpoint(p, c.ModelID) || r.Host != "" && r.Host != r.URL.Host {
		return false
	}
	has := func(name string) bool { return len(r.Header.Values(name)) == 1 && r.Header.Get(name) != "" }
	absent := func(name string) bool { return len(r.Header.Values(name)) == 0 }
	switch c.Adapter {
	case AdapterGoogleGenerateContent:
		return has("X-Goog-Api-Key") && absent("Authorization") && absent("X-Api-Key")
	case AdapterClaudeNative:
		return has("X-Api-Key") && r.Header.Get("Anthropic-Version") == "2023-06-01" && absent("Authorization") && absent("X-Goog-Api-Key")
	default:
		return has("Authorization") && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") && len(r.Header.Get("Authorization")) > len("Bearer ") && absent("X-Api-Key") && absent("X-Goog-Api-Key")
	}
}

func validPresetConfig(c GuardConfig) bool {
	p, ok := providerpreset.PlatformTextService(c.ProviderID)
	return ok && p.BaseURL() == c.Endpoint && validPresetAdapter(c.Adapter, c.ProviderID, c.ModelID) && c.ThinkingMode == "" &&
		c.MaximumOutputTokens >= 16 && (c.ResponseModelID == "" || c.ResponseModelID == c.ModelID) &&
		validBoundTextConfig(c)
}

func validPresetWire(raw []byte, c GuardConfig) bool {
	if !validPresetConfig(c) {
		return false
	}
	p, _ := providerpreset.PlatformTextService(c.ProviderID)
	messages := c.plainMessages
	if messages == nil {
		messages = []ai.PlainReplyMessage{{Role: "system", Content: c.responsesInput.System}, {Role: "user", Content: c.responsesInput.Prompt}}
	}
	want := presetTextBody(p, c.ModelID, c.MaximumOutputTokens, messages)
	var left, right map[string]any
	return utf8.Valid(raw) && decodeOfficialUsage(raw, &left) && decodeOfficialUsage(want, &right) && reflect.DeepEqual(left, right)
}

func observePreset(raw []byte, c GuardConfig, accept func(string) bool) (ObservedUsage, bool, bool) {
	var env struct {
		Error      any    `json:"error"`
		Provider   string `json:"provider"`
		Tier       string `json:"service_tier"`
		GeminiTier string `json:"serviceTier"`
		Usage      struct {
			Tier       string `json:"service_tier"`
			CacheWrite int64  `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if !utf8.Valid(raw) || !decodeOfficialUsage(raw, &env) || env.Error != nil || c.ProviderID == "openrouter" && (presetRouterOwner(c.ModelID) == "" || !strings.EqualFold(presetRouterOwner(c.ModelID), env.Provider)) ||
		env.Tier != "" && env.Tier != "default" || env.Usage.Tier != "" && env.Usage.Tier != "standard" ||
		env.GeminiTier != "" && env.GeminiTier != "STANDARD" || env.Usage.CacheWrite != 0 {
		return ObservedUsage{}, false, false
	}
	c.ResponseModelID = ""
	if c.Adapter == AdapterGoogleGenerateContent {
		c.ResponseModelID = "models/" + c.ModelID
	}
	usage := observeNativeReferenceUsage(raw, c)
	if !usage.Known || usage.PromptTokens < 1 {
		return ObservedUsage{}, false, false
	}
	valid, truncated := presetReplyValid(raw, c, accept)
	return usage, valid && usage.CompletionTokens > 0, truncated
}

func presetReplyValid(raw []byte, c GuardConfig, accept func(string) bool) (bool, bool) {
	switch c.Adapter {
	case AdapterClaudeNative:
		var r struct {
			Type    string `json:"type"`
			Role    string `json:"role"`
			Stop    string `json:"stop_reason"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if !decodeOfficialUsage(raw, &r) {
			return false, false
		}
		return r.Type == "message" && r.Role == "assistant" && r.Stop == "end_turn" && len(r.Content) == 1 && r.Content[0].Type == "text" && accept(r.Content[0].Text), r.Stop == "max_tokens"
	case AdapterGoogleGenerateContent:
		var r struct {
			Candidates []struct {
				Finish  string `json:"finishReason"`
				Content struct {
					Role  string                       `json:"role"`
					Parts []map[string]json.RawMessage `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if !decodeOfficialUsage(raw, &r) || len(r.Candidates) != 1 {
			return false, false
		}
		x := r.Candidates[0]
		if x.Finish != "STOP" || x.Content.Role != "model" || len(x.Content.Parts) != 1 {
			return false, x.Finish == "MAX_TOKENS"
		}
		var text string
		for k := range x.Content.Parts[0] {
			if k != "text" && k != "thoughtSignature" {
				return false, false
			}
		}
		return json.Unmarshal(x.Content.Parts[0]["text"], &text) == nil && accept(text), false
	default:
		var r struct {
			Choices []struct {
				Finish string `json:"finish_reason"`
			} `json:"choices"`
		}
		if !decodeOfficialUsage(raw, &r) || len(r.Choices) != 1 {
			return false, false
		}
		return validBailianTextReply(raw, accept), r.Choices[0].Finish == "length"
	}
}

func observePresetTest(w OpenAITextProbeWire, raw []byte, out OpenAITextProbeObservation) OpenAITextProbeObservation {
	p, _ := providerpreset.PlatformTextProfile(w.preset)
	accept := w.acceptsJSONTest
	if w.ability == "vision" {
		accept = func(text string) bool { return strings.EqualFold(strings.TrimSpace(text), "RED") }
	}
	usage, valid, truncated := observePreset(raw, GuardConfig{ProviderID: p.BillingService, Adapter: AdapterKind(p.Protocol), ModelID: w.model}, accept)
	out.Status = "probe_usage_unverified"
	if !usage.Known {
		return out
	}
	out.Usage = usage
	if ai.IsCommerceActionAbility(w.ability) || w.ability == "vision" {
		// observePreset verified this exact id, with an optional models/
		// resource prefix on GenerateContent.
		out.ResponseModel = w.model
	}
	out.Status = "probe_reply_unverified"
	if truncated {
		out.Status = "probe_truncated"
	} else if valid {
		out.Status = ""
		out.Passed, out.ReplyOK = true, true
	}
	return out
}
