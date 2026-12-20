package presetimage

import "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/internal/netpolicy"

func imageProbeResponseStatus(provider string, status int, obj map[string]any) int {
	single, multiple := SingleImageProbeResult(obj)
	if multiple {
		return 0
	}
	// An ID or a result URL alone cannot end a GRSai task.
	if provider == "grsai" && status == 200 && obj["status"] != "succeeded" && obj["status"] != "failed" {
		return 0
	}
	if rows, _ := obj["candidates"].([]any); provider == "google" && len(rows) == 1 {
		candidate, _ := rows[0].(map[string]any)
		content, _ := candidate["content"].(map[string]any)
		parts, _ := content["parts"].([]any)
		if candidate["finishReason"] != "STOP" || len(parts) > 1 {
			return 0
		}
	}
	return netpolicy.ProbeResponseStatus(status, obj, single)
}

// SingleImageProbeResult checks provider-independent result shapes before
// recording a completed response without a confirmed charge. This never
// makes a result billable or deliverable.
func SingleImageProbeResult(body map[string]any) (single, multiple bool) {
	for _, field := range []string{"data", "images", "candidates", "results"} {
		values, _ := body[field].([]any)
		if len(values) > 1 {
			return false, true
		}
		if len(values) == 1 {
			if single {
				return false, true
			}
			single = true
		}
	}
	usage, _ := body["usage"].(map[string]any)
	for _, field := range []string{"image_count", "generated_images"} {
		if count, ok := usage[field]; ok && count != int64(1) && count != int64(0) {
			return false, true
		}
	}
	return single, false
}
