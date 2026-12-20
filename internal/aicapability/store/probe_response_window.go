package store

import (
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// Only a complete synchronous response may end a test's exclusive hold.
// A provider request id alone does not attest completion of a new request.
func validProbeResponse(f ai.InvocationRecord) bool {
	p := f.PlatformVerification
	q := p.TextTest
	if q.ResponseStatus == 0 && q.ReturnedAt.IsZero() {
		return true
	}
	if !p.Sent || f.Outcome != ai.InvocationDispatched || q.ReturnedAt.Before(f.StartedAt) || q.ReturnedAt.Location() != time.UTC {
		return false
	}
	switch q.ResponseStatus {
	case 200:
		return f.ErrorCode == "probe_usage_unverified"
	case 400, 422:
		return f.ErrorCode == "probe_invalid_request"
	case 401:
		return f.ErrorCode == "probe_authentication"
	case 403:
		return f.ErrorCode == "probe_permission"
	case 404:
		return f.ErrorCode == "probe_model_not_accessible"
	case 429:
		return f.ErrorCode == "probe_rate_limit" || f.ErrorCode == "probe_quota"
	case 500, 503:
		return f.ErrorCode == "probe_provider_error"
	}
	return false
}

func validSentProbeUpdate(q *ai.TextTestEvidence, original, proposed invocationRow) bool {
	if original.ErrorCode == "probe_usage_bound_exceeded" && proposed.ErrorCode != original.ErrorCode {
		return false
	}
	if !proposed.UsageKnown {
		return original.ErrorCode == proposed.ErrorCode && original.ProviderRequestID == proposed.ProviderRequestID
	}
	// Late counters can settle the charge. They cannot turn a confirmed
	// refusal into a test that qualifies a model for enterprise use.
	return !q.RejectedResponse() || proposed.Outcome == string(ai.InvocationUsageObservedFailed)
}

// The full rolling minute starts no earlier than the receipt, including
// for image generation that completes after the signed offer has expired.
func probeWindowEnd(q *ai.TextTestEvidence) time.Time {
	at := q.Expires.UTC()
	if q.ReturnedAt.After(at) {
		at = q.ReturnedAt
	}
	return at.Add(time.Minute)
}

// NewTextTestAfter only authorizes displaying a manual action. The ledger
// always rechecks identity, pending charges and remaining budget under lock.
func NewTextTestAfter(f ai.InvocationRecord) *time.Time {
	if f.Outcome != ai.InvocationDispatched || validateTextTestUsage(f) != nil {
		return nil
	}
	p := f.PlatformVerification
	q := p.TextTest
	if !p.Sent {
		return nil
	}
	if q.ResponseStatus == 0 {
		// Previously recorded ordinary OpenAI responses have no response timestamp.
		if f.ProviderID != "openai" || f.ErrorCode != "probe_usage_unverified" || f.ProviderRequestID == "" || q.Ability != "" || q.InputCount <= 0 {
			return nil
		}
	}
	at := probeWindowEnd(q)
	if q.RejectedResponse() {
		at = q.ReturnedAt
	}
	return &at
}
