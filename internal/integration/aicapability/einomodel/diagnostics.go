package einomodel

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"

	"github.com/openai/openai-go/v3/responses"
	"github.com/sirupsen/logrus"
)

type textDiagnosticKey struct{}

// TextValidationReason carries a closed validation category without model text.
type TextValidationReason string

const (
	TextInvalidJSON     TextValidationReason = "invalid_json"
	TextInvalidFields   TextValidationReason = "invalid_fields"
	TextInvalidMode     TextValidationReason = "invalid_mode"
	TextInvalidText     TextValidationReason = "invalid_text"
	TextEmpty           TextValidationReason = "empty_text"
	TextOuterWhitespace TextValidationReason = "text_outer_whitespace"
	TextTooLong         TextValidationReason = "text_too_long"
)

func (r TextValidationReason) Error() string { return ErrInvalid.Error() }
func (r TextValidationReason) Unwrap() error { return ErrInvalid }

func (d *textDiagnostics) setOutputValidationReason(err error) {
	var reason TextValidationReason
	if errors.As(err, &reason) {
		switch reason {
		case TextInvalidJSON, TextInvalidFields, TextInvalidMode, TextInvalidText, TextEmpty, TextOuterWhitespace, TextTooLong:
			d.set("validation_reason", string(reason))
		}
	}
}

// Diagnostics are local log metadata, never invocation, usage or recovery facts.
// In particular, a transport handoff does not prove the provider received it.
type textDiagnostics struct {
	logger    *logrus.Entry
	started   time.Time
	caller    context.Context
	mu        sync.Mutex
	fields    logrus.Fields
	status    int
	validJSON bool
}

func newTextDiagnostics(ctx context.Context, invocationID string, logger *logrus.Entry) *textDiagnostics {
	d := &textDiagnostics{logger: logger, started: time.Now(), caller: ctx,
		fields: logrus.Fields{"event": "governed_text_diagnostic", "handoffs": 0}}
	if invocationID != "" {
		d.fields["invocation_id_hash"] = diagnosticHash(invocationID)
	}
	return d
}

func diagnosticHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func diagnosticContextState(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "deadline_exceeded"
	}
	if ctx.Err() != nil {
		return "canceled"
	}
	return "active"
}

func diagnosticErrorCategory(err error) string {
	var dns *net.DNSError
	var authority x509.UnknownAuthorityError
	var certificate x509.CertificateInvalidError
	var network net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.As(err, &dns):
		return "dns_error"
	case errors.As(err, &authority), errors.As(err, &certificate):
		return "tls_certificate_error"
	case errors.As(err, &network) && network.Timeout():
		return "network_timeout"
	default:
		return "transport_error"
	}
}

func (d *textDiagnostics) set(key string, value any) {
	d.mu.Lock()
	d.fields[key] = value
	d.mu.Unlock()
}

// Both sources are opaque, bounded hashes. Even a well-formed provider ID can
// echo a credential or private input; no raw ID is safe merely due to its shape.
func (d *textDiagnostics) response(status int, requestID string, raw []byte, adapter AdapterKind) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if status >= 100 && status <= 599 {
		d.status = status
		d.fields["http_status"] = status
	}
	if len(requestID) > 0 && len(requestID) <= 128 {
		d.fields["http_request_id_hash"] = diagnosticHash(requestID)
	}
	d.validJSON = json.Valid(raw)
	if adapter == AdapterOpenAICompatible && d.validJSON {
		var metadata struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &metadata) == nil && len(metadata.ID) > 0 && len(metadata.ID) <= 128 {
			d.fields["completion_id_hash"] = diagnosticHash(metadata.ID)
		}
	}
}

// A provider status is diagnostic only. An absent reason or counter cannot
// be reconstructed from the configured limit or substituted for ledger usage.
func (d *textDiagnostics) setBailianResponse(response *responses.Response, usage ObservedUsage, outputLimit int, issue string, textPresent bool) {
	status := "unknown"
	switch response.Status {
	case responses.ResponseStatusCompleted, responses.ResponseStatusIncomplete, responses.ResponseStatusFailed,
		responses.ResponseStatusCancelled, responses.ResponseStatusInProgress, responses.ResponseStatusQueued:
		status = string(response.Status)
	}

	stopReason := "unknown"
	if response.Status == responses.ResponseStatusIncomplete {
		switch response.IncompleteDetails.Reason {
		case "max_output_tokens", "content_filter":
			stopReason = response.IncompleteDetails.Reason
		}
	}

	if issue == "invalid_completed_output" && !textPresent {
		issue = "empty_output"
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.fields["response_status"] = status
	d.fields["response_stop_reason"] = stopReason
	d.fields["response_text_present"] = textPresent
	d.fields["response_output_limit"] = outputLimit
	if issue != "" {
		d.fields["response_output_issue"] = issue
	}
	if usage.Known {
		d.fields["response_output_tokens"] = usage.CompletionTokens
		details := response.Usage.OutputTokensDetails
		if details.JSON.ReasoningTokens.Valid() {
			d.fields["response_reasoning_tokens"] = details.ReasoningTokens
		}
	}
}

func hasResponseOutputText(response *responses.Response) bool {
	for _, item := range response.Output {
		if item.Type != "message" || item.Role != "assistant" {
			continue
		}
		for _, content := range item.Content {
			if content.Type == "output_text" && strings.TrimSpace(content.Text) != "" {
				return true
			}
		}
	}
	return false
}

func (d *textDiagnostics) sdkCategory(err error) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.status >= 300 {
		return "http_error"
	}
	var syntax *json.SyntaxError
	var valueType *json.UnmarshalTypeError
	if d.status >= 200 && (!d.validJSON || errors.As(err, &syntax) || errors.As(err, &valueType)) {
		return "response_json_invalid"
	}
	return "sdk_error"
}

func (d *textDiagnostics) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		DNSStart:             func(httptrace.DNSStartInfo) { d.set("network_phase", "dns") },
		ConnectStart:         func(string, string) { d.set("network_phase", "connect") },
		TLSHandshakeStart:    func() { d.set("network_phase", "tls") },
		TLSHandshakeDone:     func(tls.ConnectionState, error) { d.set("network_phase", "tls_done") },
		WroteRequest:         func(httptrace.WroteRequestInfo) { d.set("network_phase", "write_attempt_done") },
		GotFirstResponseByte: func() { d.set("network_phase", "first_response_byte") },
	}
}

func (d *textDiagnostics) emit(ctx context.Context, stage, category string) {
	if d == nil || d.logger == nil {
		return
	}
	d.mu.Lock()
	fields := make(logrus.Fields, len(d.fields)+5)
	for key, value := range d.fields {
		fields[key] = value
	}
	d.mu.Unlock()
	fields["stage"], fields["category"] = stage, category
	fields["context_state"], fields["caller_context_state"] = diagnosticContextState(ctx), diagnosticContextState(d.caller)
	fields["elapsed_ms"] = min(max(time.Since(d.started).Milliseconds(), 0), int64(120000))
	entry := d.logger.WithFields(fields)
	if category == "recorded" || category == "response_received" {
		entry.Info("governed text diagnostic")
	} else {
		entry.Warn("governed text diagnostic")
	}
}
