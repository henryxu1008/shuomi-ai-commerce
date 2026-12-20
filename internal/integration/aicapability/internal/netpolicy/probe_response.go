package netpolicy

import "strings"

// ProbeRejection maps only the explicit synchronous rejection statuses.
func ProbeRejection(code int) string {
	switch code {
	case 400, 422:
		return "probe_invalid_request"
	case 401:
		return "probe_authentication"
	case 403:
		return "probe_permission"
	case 404:
		return "probe_model_not_accessible"
	case 429:
		return "probe_rate_limit"
	}
	return ""
}

// ProbeResponseStatus accepts only complete responses. Adapters provide
// protocol-specific evidence of a finished result, never evidence of cost.
// A request identifier, a gateway response or an asynchronous acceptance
// does not establish that processing stopped.
func ProbeResponseStatus(code int, body map[string]any, finished bool) int {
	output, _ := body["output"].(map[string]any)
	refused := ProbeRejection(code) != ""
	var terminal, failed, task bool
	for _, part := range []map[string]any{body, output} {
		for _, name := range []string{"status", "task_status", "taskStatus", "state"} {
			if v, ok := part[name]; ok {
				s, _ := v.(string)
				if refused && name == "status" && (v == int64(code) || strings.EqualFold(s, "error")) {
					continue
				}
				switch strings.ToLower(s) {
				case "completed", "succeeded", "incomplete", "cancelled", "canceled":
				case "failed":
					failed = true
				default:
					return 0
				}
				terminal = true
			}
		}
		for _, name := range []string{"task_id", "taskId", "job_id", "jobId", "operation"} {
			if part[name] != nil {
				task = true
			}
		}
	}
	if task && !terminal {
		return 0
	}
	switch code {
	case 400, 401, 403, 404, 422, 429:
		// An HTTP rejection and a success-shaped or metered body conflict.
		// Only the adapter's normal billing parser can settle such a response.
		if !finished && (!terminal || failed) && body["usage"] == nil && body["usageMetadata"] == nil {
			return code
		}
	case 200:
		if finished || terminal {
			return code
		}
	case 500, 503:
		if failed && (body["error"] != nil || body["code"] != nil || output["code"] != nil) {
			return code
		}
	}
	return 0
}
