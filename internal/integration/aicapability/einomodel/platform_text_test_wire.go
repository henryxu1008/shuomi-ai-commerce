package einomodel

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// PlatformTestWire only exposes a digest. The endpoint, fixed prompt and
// count projection cannot be supplied by a browser or a model settings draft.
type PlatformTestWire struct {
	wire  OpenAITextProbeWire
	image *presetImageWire
}

func (w PlatformTestWire) Digest() string { return w.wire.Digest() }

func NewPlatformTestWire(provider, base, model, responseModel string, output int) (PlatformTestWire, bool) {
	var wire OpenAITextProbeWire
	var ok bool
	if !aicapability.ValidRegisteredPlatformTextModel(model) || responseModel != "" && !aicapability.ValidRegisteredPlatformTextModel(responseModel) {
		return PlatformTestWire{}, false
	}
	switch provider {
	case "openai":
		if base != credential.OfficialOpenAIBaseURL || output < 16 || output > 192 {
			return PlatformTestWire{}, false
		}
		wire, ok = newResponsesProbeWire(model, output, miniInstruction, aicapability.TextTestVersion)
	case "bailian":
		wire, ok = NewBailianPlainChatVerificationWire(base, model, output)
		wire.fixedVersion = aicapability.TextTestVersion
	}
	if !ok {
		return PlatformTestWire{}, false
	}
	wire.responseModel = responseModel
	return PlatformTestWire{wire: wire}, true
}

func CountPlatformTestInput(ctx context.Context, w PlatformTestWire, key string, gate func(context.Context) bool, transport http.RoundTripper) (int64, string) {
	p := w.wire
	if p.fixedVersion != aicapability.TextTestVersion || p.plain || p.bailianEndpoint != "" || p.ability == "generation" || p.ability == "editing" || key == "" || gate == nil || transport == nil {
		return 0, "input-count-failed"
	}
	var count OpenAISolCountWire
	var err error
	if p.ability == "vision" && len(p.countBody) > 0 {
		count = OpenAISolCountWire{Endpoint: OpenAISolCountEndpoint, Body: p.countBody, CreateSHA: p.digest, CountSHA: wireSHA(p.countBody)}
		return countBoundedInput(ctx, count, key, gate, transport, 4096)
	}
	if aicapability.IsCommerceActionAbility(p.ability) {
		expected, ok := NewOwnedCommerceProtocolTestWire(credential.OfficialOpenAIBaseURL, p.model, p.responseModel, p.ability)
		if !ok || expected.Digest() != p.digest || string(expected.wire.body) != string(p.body) || string(expected.wire.countBody) != string(p.countBody) {
			return 0, "input-count-failed"
		}
		count = OpenAISolCountWire{Endpoint: OpenAISolCountEndpoint, Body: p.countBody, CreateSHA: p.digest, CountSHA: wireSHA(p.countBody)}
		return countBoundedInput(ctx, count, key, gate, transport, aicapability.CommerceActionTestInput)
	}
	if p.openaiJSON {
		count, err = projectPlatformOpenAICount(p)
	} else {
		count, err = projectResponseCount(p.body, p.digest, p.model, miniInstruction, int64(p.output))
	}
	if err != nil {
		return 0, "input-count-failed"
	}
	return countResponseInput(ctx, count, key, gate, transport)
}

func SendPlatformTest(ctx context.Context, w PlatformTestWire, id, key string, expires time.Time, gate func(context.Context) bool, transport http.RoundTripper) OpenAITextProbeObservation {
	if w.wire.fixedVersion != aicapability.TextTestVersion || expires.IsZero() {
		return OpenAITextProbeObservation{}
	}
	if w.image != nil {
		return w.image.send(ctx, key, expires, gate, transport)
	}
	return sendPlatformTextProbe(ctx, w.wire, id, key, expires, gate, transport)
}

func observePlatformTest(w OpenAITextProbeWire, raw []byte, out OpenAITextProbeObservation) OpenAITextProbeObservation {
	out.Status = "probe_usage_unverified"
	var envelope struct {
		Model   string `json:"model"`
		Status  string `json:"status"`
		Choices []struct {
			Finish string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			InputDetails struct {
				Cached int64 `json:"cached_tokens"`
			} `json:"input_tokens_details"`
			PromptDetails struct {
				Cached int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	cfg := GuardConfig{ModelID: w.model, ResponseModelID: w.responseModel, Adapter: AdapterOpenAIResponses, AdapterPolicyVersion: OpenAIRegisteredResponsesPolicy, MaximumOutputTokens: w.output, platformProbeMetering: true}
	if !utf8.Valid(raw) || !decodeOfficialUsage(raw, &envelope) || !matchesResponseModel(envelope.Model, cfg) {
		return out
	}
	out.ResponseModel = envelope.Model
	var replyOK bool
	accept := func(text string) bool {
		if w.ability == "vision" {
			replyOK = strings.EqualFold(strings.TrimSpace(text), "RED")
			return replyOK
		}
		replyOK = strings.TrimSpace(text) == openAITextProbeReply
		return strings.TrimSpace(text) != ""
	}
	var usage ObservedUsage
	var valid, truncated bool
	cached := envelope.Usage.InputDetails.Cached
	if w.plain {
		if !plainChatVerificationDefaultTier(raw) || (w.bailianJSON || w.ability == "vision") && !bailianNonThinkingUsage(raw) {
			return out
		}
		usage = observeReferenceTextUsage(raw)
		valid = checkChatReply(raw, accept)
		if w.bailianJSON {
			valid = validBailianTextReply(raw, exactPlatformTestReply)
			replyOK = valid
		}
		truncated = len(envelope.Choices) == 1 && envelope.Choices[0].Finish == "length"
		cached = envelope.Usage.PromptDetails.Cached
	} else {
		if !fixedMiniResponseEnvelope(raw) {
			return out
		}
		if aicapability.IsCommerceActionAbility(w.ability) {
			cfg.AdapterPolicyVersion = aicapability.PlatformOpenAITextPolicy
			cfg.operation = aicapability.OperationCommerceGoalDecision
			// The exact model snapshot, action and reference are mandatory;
			// accepted JSON alone is not a strict capability proof.
			valid = envelope.Model == w.responseModel && checkResponsesReply(raw, envelope.Model, func(text string) bool { return exactCommerceActionTestReply(text, w.ability) })
			replyOK = valid
		} else if w.openaiJSON {
			cfg.AdapterPolicyVersion = aicapability.PlatformOpenAITextPolicy
			valid = checkResponsesReply(raw, envelope.Model, exactPlatformTestReply)
			replyOK = valid
		} else {
			valid = checkResponsesReply(raw, envelope.Model, accept)
			if w.ability == "vision" && w.responseModel != "" && envelope.Model != w.responseModel {
				// Retain the billed usage, but an alias cannot attest a snapshot.
				valid, replyOK = false, false
			}
		}
		usage, _ = observeResponsesTextUsage(raw, cfg)
		truncated = envelope.Status == "incomplete"
	}
	if !usage.Known || usage.BillableUsage == nil || usage.PromptTokens < 1 || cached < 0 || cached > int64(usage.PromptTokens) {
		return out
	}
	out.Usage, out.CachedTokens = usage, cached
	out.Status = "probe_reply_unverified"
	if truncated {
		out.Status = "probe_truncated"
	} else if valid && usage.CompletionTokens > 0 {
		out.Passed, out.ReplyOK, out.Status = true, replyOK, ""
	}
	return out
}
