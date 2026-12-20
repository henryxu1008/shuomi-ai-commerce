package einomodel

import (
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/internal/netpolicy"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/presetimage"
	strict "sigs.k8s.io/json"
)

// A response is evidence of completion independently of its meter. It does
// not need an X-Request-Id and cannot establish a zero-cost rejection.
func observeManualProbe(w OpenAITextProbeWire, resp *http.Response, out OpenAITextProbeObservation) OpenAITextProbeObservation {
	status := resp.StatusCode
	refused := netpolicy.ProbeRejection(status)
	if refused != "" {
		out.Status = refused
	} else if status != 200 {
		if status < 400 || status >= 600 {
			return out
		}
		out.Status = "probe_provider_error"
	}
	image := w.ability == "generation" || w.ability == "editing"
	openAIImage := image && w.bailianEndpoint == ""
	limit := 64 << 10
	if openAIImage {
		limit = 48 << 20
	}
	isJSON := fixedMiniResponseJSON(resp.Header)
	if refused == "" && !isJSON {
		return out
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil || len(raw) > limit || !utf8.Valid(raw) || resp.ContentLength > 0 && int64(len(raw)) != resp.ContentLength {
		return out
	}
	if refused != "" && len(raw) == 0 {
		out.ResponseStatus = status
		return out
	}
	if !isJSON {
		return out
	}
	// Use the original adapter before doing any secondary envelope checks.
	// Do not materialize a second copy of a complete inline image.
	if status == 200 || openAIImage {
		var obs OpenAITextProbeObservation
		switch {
		case w.preset != "":
			obs = observePresetTest(w, raw, out)
		case openAIImage:
			obs = observeOpenAIImageProbe(w, raw, out, status == 200)
		case image:
			obs = observeSingleImageProbe(raw, out)
		default:
			obs = observePlatformTest(w, raw, out)
		}
		if obs.Usage.Known {
			// Missing cached-input prices can still prevent settlement.
			if obs.CachedTokens > 0 {
				obs.ResponseStatus = probeEnvelopeStatus(status, raw, image, &obs)
			}
			return obs
		}
	}
	out.ResponseStatus = probeEnvelopeStatus(status, raw, image, &out)
	if status == 200 && out.ResponseStatus != 0 {
		out.Status = "probe_usage_unverified"
	}
	return out
}

func probeEnvelopeStatus(status int, raw []byte, image bool, out *OpenAITextProbeObservation) int {
	var body map[string]any
	issues, err := strict.UnmarshalStrict(raw, &body, strict.DisallowDuplicateFields)
	if err != nil || len(issues) != 0 || body == nil {
		return 0
	}
	if status == 429 {
		refusal, _ := body["error"].(map[string]any)
		if refusal["code"] == "insufficient_quota" {
			out.Status = "probe_quota"
		}
	}
	return manualResponseStatus(status, body, image)
}

func manualResponseStatus(code int, obj map[string]any, image bool) int {
	var done bool
	if image {
		single, multiple := presetimage.SingleImageProbeResult(obj)
		if multiple {
			return 0
		}
		done = single
		if output, ok := obj["output"].(map[string]any); ok {
			choices, _ := output["choices"].([]any)
			if len(choices) > 1 {
				return 0
			}
			if len(choices) == 1 {
				item, _ := choices[0].(map[string]any)
				msg, _ := item["message"].(map[string]any)
				content, _ := msg["content"].([]any)
				if len(content) > 1 {
					return 0
				}
				done = item["finish_reason"] == "stop"
			}
		}
	} else {
		done = obj["type"] == "message" && obj["stop_reason"] != nil
		for _, spec := range [][2]string{{"choices", "finish_reason"}, {"candidates", "finishReason"}} {
			rows, _ := obj[spec[0]].([]any)
			if len(rows) == 1 {
				item, _ := rows[0].(map[string]any)
				reason, _ := item[spec[1]].(string)
				switch reason {
				case "stop", "length", "content_filter", "tool_calls", "STOP", "MAX_TOKENS", "SAFETY":
					done = true
				default:
					return 0
				}
			}
		}
	}
	return netpolicy.ProbeResponseStatus(code, obj, done)
}
