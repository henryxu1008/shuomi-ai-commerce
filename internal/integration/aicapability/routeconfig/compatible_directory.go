package routeconfiguration

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	strictjson "sigs.k8s.io/json"
)

// CompatibleModelDirectoryGrant authorizes only the read-only /v1/models
// endpoint of one registered ordinary Chat account at the given key revision.
type CompatibleModelDirectoryGrant struct {
	ConnectionID string `json:"connectionId"`
	Revision     int64  `json:"revision"`
}

func (g CompatibleModelDirectoryGrant) Valid(org string) bool {
	return credential.ValidID(org) && org != credential.PlatformOwner && credential.IsRegisteredConnection(g.ConnectionID) && g.Revision > 0 && g.Revision < 1<<62
}

type compatibleDirectory struct {
	org       string
	grant     CompatibleModelDirectoryGrant
	secrets   credential.SecretReader
	transport http.RoundTripper
	throttle  officialModelDirectory
}

func (q *ModelQuery) SetCompatibleModelDirectory(org string, g CompatibleModelDirectoryGrant, secrets credential.SecretReader, transport http.RoundTripper) error {
	if q == nil || q.managed == nil || q.managed.Registrations == nil || q.metadata == nil || q.compatibleDirectory != nil || secrets == nil || !g.Valid(org) {
		return credential.ErrInvalid
	}
	if transport == nil {
		t := governed.NewRegisteredChannelTransport()
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
		t.DisableCompression = true
		t.MaxResponseHeaderBytes = 32 << 10
		transport = t
	}
	q.compatibleDirectory = &compatibleDirectory{org: org, grant: g, secrets: secrets, transport: transport}
	return nil
}

func (q *ModelQuery) ListCompatibleDirectory(ctx context.Context, org, id string, revision int64, authorize func(context.Context) bool) (ProviderResult, error) {
	var zero ProviderResult
	if q == nil || q.compatibleDirectory == nil || ctx == nil || ctx.Err() != nil || authorize == nil || !authorize(ctx) {
		return zero, ErrModelQueryForbidden
	}
	d := q.compatibleDirectory
	if org != d.org || id != d.grant.ConnectionID || revision != d.grant.Revision {
		return zero, ErrModelQueryForbidden
	}
	read := func() (credential.Registration, credential.Metadata, error) {
		reg, err := q.managed.Registrations.Registration(ctx, org, id)
		if err != nil {
			return reg, credential.Metadata{}, err
		}
		row, err := q.metadata.Metadata(ctx, org, id)
		if err != nil {
			return reg, row, err
		}
		if reg.Template != credential.CompatibleMiniTemplate || reg.OrganizationID != org || reg.ConnectionID != id || !reg.Matches(row) ||
			row.Channel != credential.CompatibleOpenAIChannel || row.BaseURL == "" || row.BaseURL == credential.OfficialOpenAIBaseURL || row.BaseURL != credential.CompatibleBaseURL(row.BaseURL) ||
			!row.Enabled || !row.KeyPresent || row.Revision != revision {
			return reg, row, credential.ErrConflict
		}
		return reg, row, nil
	}
	reg, row, err := read()
	if err != nil {
		return zero, err
	}
	recheck := func() error {
		latest, meta, e := read()
		if e != nil {
			return e
		}
		if latest != reg || meta != row {
			return credential.ErrConflict
		}
		if ctx.Err() != nil || !authorize(ctx) {
			return ErrModelQueryForbidden
		}
		return nil
	}
	now := time.Now().UTC()
	if ok, retry := d.throttle.begin(now); !ok {
		return ProviderResult{Status: "throttled", CheckedAt: now, RetryAfter: retry}, nil
	}
	sent := false
	var result ProviderResult
	defer func() { d.throttle.finish(result, sent) }()
	if err = recheck(); err != nil {
		return zero, err
	}
	secret, err := d.secrets.Resolve(ctx, org, id, row.Reference)
	if err != nil || secret.Metadata != row || strings.TrimSpace(secret.APIKey) == "" {
		return zero, credential.ErrConflict
	}
	if err = recheck(); err != nil {
		return zero, err
	}
	sent = true
	result = d.read(ctx, row.BaseURL, secret.APIKey)
	if err = recheck(); err != nil {
		return zero, err
	}
	return result, nil
}

func (d *compatibleDirectory) read(ctx context.Context, base, key string) ProviderResult {
	ctx, cancel := context.WithTimeout(ctx, modelQueryDeadline)
	defer cancel()
	result := ProviderResult{Status: "unavailable", CheckedAt: time.Now().UTC()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return result
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := d.transport.RoundTrip(req)
	result.CheckedAt = time.Now().UTC()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			result.Status = "timeout"
		}
		return result
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		result.Status = "denied"
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		result.Status = "unsupported"
	case http.StatusTooManyRequests:
		result.Status = "throttled"
		result.RetryAfter = directoryRetryAfter(resp.Header.Get("Retry-After"), result.CheckedAt)
	case http.StatusOK:
		result.Status = "unconfirmed"
		media, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if err != nil || len(resp.Header.Values("Content-Type")) != 1 || media != "application/json" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") ||
			resp.Header.Get("Content-Encoding") != "" || len(resp.Header.Values("Link")) > 0 ||
			len(resp.Header.Values("Content-Range")) > 0 || len(resp.Header.Values("X-Next-Page")) > 0 {
			return result
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, directoryLimit+1))
		result.CheckedAt = time.Now().UTC()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			result.Status = "timeout"
		} else if err == nil && len(raw) <= directoryLimit && utf8.Valid(raw) {
			result.Models, result.Status = compatibleModels(raw, key)
		}
	}
	return result
}

// Only a complete, explicitly empty list permits manual entry. Dropping
// unsupported IDs, ambiguous fields or a next page must not grant it.
func compatibleModels(raw []byte, key string) ([]string, string) {
	var page struct {
		Object string            `json:"object"`
		Data   []json.RawMessage `json:"data"`
		More   json.RawMessage   `json:"has_more"`
	}
	violations, err := strictjson.UnmarshalStrict(raw, &page, strictjson.DisallowDuplicateFields, strictjson.DisallowUnknownFields)
	if err != nil || len(violations) > 0 || page.Object != "list" || page.Data == nil || len(page.Data) > 1024 || page.More != nil && string(page.More) != "false" {
		return nil, "unconfirmed"
	}
	if len(page.Data) == 0 {
		return nil, "empty"
	}
	models := make([]string, 0, len(page.Data))
	seen := make(map[string]bool, len(page.Data))
	for _, encoded := range page.Data {
		var item struct {
			ID     string `json:"id"`
			Object string `json:"object"`
		}
		violations, err := strictjson.UnmarshalStrict(encoded, &item, strictjson.DisallowDuplicateFields)
		if err != nil || len(violations) > 0 || item.Object != "model" || !aicapability.ValidRegisteredPlainChatModel(item.ID) || strings.Contains(item.ID, key) {
			return nil, "unconfirmed"
		}
		if !seen[item.ID] {
			models = append(models, item.ID)
			seen[item.ID] = true
		}
	}
	return models, "listed"
}
