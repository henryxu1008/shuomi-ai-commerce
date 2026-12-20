package routeconfiguration

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	strictjson "sigs.k8s.io/json"
)

const PlatformBailianDirectoryMaxPage = 100
const platformBailianDirectoryPageSize = 20

// Deployment-only opt-in, tied to a single stored platform account and key
// revision. The reserved credential-owner organization cannot authorize calls.
type PlatformBailianDirectoryGrant struct {
	OrganizationID string `json:"organizationId"`
	ConnectionID   string `json:"connectionId"`
	Revision       int64  `json:"revision"`
}

func (g PlatformBailianDirectoryGrant) Validate() error {
	if !credential.ValidID(g.OrganizationID) || g.OrganizationID == credential.PlatformOwner ||
		!credential.IsRegisteredConnection(g.ConnectionID) || g.Revision <= 0 || g.Revision >= 1<<62 {
		return credential.ErrInvalid
	}
	return nil
}

type PlatformBailianDirectorySecrets interface {
	ResolvePlatformBailianDirectory(context.Context, credential.Metadata) (credential.Secret, error)
}

type PlatformBailianDirectoryResult struct {
	Status     string     `json:"status"`
	Page       int        `json:"page"`
	HasMore    bool       `json:"hasMore"`
	Models     []string   `json:"models"`
	RetryAfter *time.Time `json:"retryAfter,omitempty"`
}

type platformBailianDirectory struct {
	grant     PlatformBailianDirectoryGrant
	secrets   PlatformBailianDirectorySecrets
	transport http.RoundTripper
	// Request-local projection for the shared account directory only. A
	// deployment-scoped text-only grant must keep its original TG filter.
	abilities map[string][]string
	// Reuse the existing bounded outbound scheduling; do not share OpenAI state.
	throttle officialModelDirectory
}

func (q *ModelQuery) SetPlatformBailianDirectory(grant PlatformBailianDirectoryGrant, secrets PlatformBailianDirectorySecrets, transport http.RoundTripper) error {
	if q == nil || q.managed == nil || q.managed.Registrations == nil || q.metadata == nil ||
		q.platformBailianDirectory != nil || secrets == nil || grant.Validate() != nil {
		return credential.ErrInvalid
	}
	if transport == nil {
		t := governed.NewRegisteredChannelTransport()
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
		t.DisableCompression = true
		t.MaxResponseHeaderBytes = 32 << 10
		transport = t
	}
	q.platformBailianDirectory = &platformBailianDirectory{grant: grant, secrets: secrets, transport: transport}
	return nil
}

func (q *ModelQuery) PlatformBailianDirectoryTarget(viewer string, c credential.ManagedConnection) bool {
	if q == nil || q.platformBailianDirectory == nil || c.Registration == nil {
		return false
	}
	g := q.platformBailianDirectory.grant
	m := (credential.Metadata{OrganizationID: c.OrganizationID, ConnectionID: c.ConnectionID, Provider: c.Provider, Channel: c.Channel,
		Account: c.Account, Region: c.Region, BaseURL: c.BaseURL, Revision: c.Revision, Enabled: c.Enabled, KeyPresent: c.KeyPresent}).WithIdentity()
	return g.OrganizationID == viewer && g.ConnectionID == c.ConnectionID && g.Revision == c.Revision &&
		m.Enabled && m.KeyPresent && registeredBailianDraftAccount(*c.Registration, m, c.ConnectionID)
}

func (q *ModelQuery) ListPlatformBailianDirectory(ctx context.Context, viewer, id string, revision int64, page int, authorize func(context.Context) bool) (PlatformBailianDirectoryResult, error) {
	var zero PlatformBailianDirectoryResult
	if ctx == nil || ctx.Err() != nil || authorize == nil || !authorize(ctx) {
		return zero, ErrModelQueryForbidden
	}
	if !credential.ValidID(viewer) || !credential.IsRegisteredConnection(id) || revision <= 0 || revision >= 1<<62 ||
		page < 1 || page > PlatformBailianDirectoryMaxPage {
		return zero, credential.ErrInvalid
	}
	if q == nil || q.platformBailianDirectory == nil {
		return zero, credential.ErrUnavailable
	}
	d := q.platformBailianDirectory
	if d.grant.OrganizationID != viewer || d.grant.ConnectionID != id {
		return zero, ErrModelQueryForbidden
	}
	if d.grant.Revision != revision {
		return zero, credential.ErrConflict
	}
	read := func() (credential.Registration, credential.Metadata, error) {
		reg, e := q.managed.Registrations.Registration(ctx, credential.PlatformOwner, id)
		if e != nil {
			return reg, credential.Metadata{}, e
		}
		row, e := q.metadata.Metadata(ctx, credential.PlatformOwner, id)
		if e != nil {
			return reg, row, e
		}
		if !registeredBailianDraftAccount(reg, row, id) || row.Revision != revision || !row.Enabled || !row.KeyPresent ||
			row.Reference == "" || row.Reference != row.WithIdentity().Reference {
			return reg, row, credential.ErrConflict
		}
		return reg, row, nil
	}
	reg, row, e := read()
	if e != nil {
		return zero, e
	}
	check := func() error {
		if ctx.Err() != nil || !authorize(ctx) {
			return ErrModelQueryForbidden
		}
		fresh, meta, e := read()
		if e != nil {
			return e
		}
		if fresh != reg || meta != row {
			return credential.ErrConflict
		}
		return ctx.Err()
	}
	if e = check(); e != nil {
		return zero, e
	}
	if ok, after := d.throttle.begin(time.Now().UTC()); !ok {
		return PlatformBailianDirectoryResult{Status: "throttled", Page: page, Models: []string{}, RetryAfter: after}, nil
	}
	sent := false
	result := zero
	defer func() { d.throttle.finish(ProviderResult{RetryAfter: result.RetryAfter}, sent) }()
	secret, e := d.secrets.ResolvePlatformBailianDirectory(ctx, row)
	if errors.Is(e, credential.ErrChanged) || errors.Is(e, credential.ErrNotFound) {
		return zero, credential.ErrConflict
	}
	if e != nil {
		return zero, e
	}
	if secret.Metadata != row || strings.TrimSpace(secret.APIKey) == "" {
		return zero, credential.ErrConflict
	}
	if e = check(); e != nil {
		return zero, e
	}
	sent = true
	result = d.read(ctx, row.BaseURL, secret.APIKey, page)
	if e = check(); e != nil {
		return zero, e
	}
	return result, nil
}

func platformBailianDirectoryURL(base string, page int) string {
	return bailianDirectoryURL(base, page, false)
}
func bailianDirectoryURL(base string, page int, unified bool) string {
	if base == "" || credential.BailianResponsesBaseURL(base) != base || page < 1 || page > PlatformBailianDirectoryMaxPage {
		return ""
	}
	// The saved URL has one canonical HTTPS host; derive the documented native
	// path from its origin, not via a compatible-mode suffix or a caller URL.
	u, e := url.Parse(base)
	if e != nil || u.Host == "" {
		return ""
	}
	u.Path = "/api/v1/models"
	query := url.Values{"capabilities": {"TG"}, "page_no": {strconv.Itoa(page)}, "page_size": {strconv.Itoa(platformBailianDirectoryPageSize)}}
	if unified {
		query.Add("capabilities", "VU")
		query.Add("capabilities", "IG")
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func (d *platformBailianDirectory) read(ctx context.Context, base, key string, page int) PlatformBailianDirectoryResult {
	result := PlatformBailianDirectoryResult{Status: "unavailable", Page: page, Models: []string{}}
	endpoint := bailianDirectoryURL(base, page, d.abilities != nil)
	if endpoint == "" {
		return result
	}
	ctx, cancel := context.WithTimeout(ctx, modelQueryDeadline)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if e != nil {
		return result
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	response, e := d.transport.RoundTrip(req)
	if e != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(e, context.DeadlineExceeded) {
			result.Status = "timeout"
		}
		return result
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusUnauthorized:
		result.Status = "authentication-rejected"
		return result
	case http.StatusForbidden:
		result.Status = "permission-denied"
		return result
	case http.StatusTooManyRequests:
		result.Status = "throttled"
		result.RetryAfter = directoryRetryAfter(response.Header.Get("Retry-After"), time.Now().UTC())
		return result
	case http.StatusOK:
	default:
		return result // Including 3xx; this transport does not follow redirects.
	}
	result.Status = "unconfirmed"
	media, params, e := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if e != nil || len(response.Header.Values("Content-Type")) != 1 || media != "application/json" ||
		(params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		return result
	}
	raw, e := io.ReadAll(io.LimitReader(response.Body, directoryLimit+1))
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(e, context.DeadlineExceeded) {
		result.Status = "timeout"
		return result
	}
	if e != nil || len(raw) > directoryLimit || !utf8.Valid(raw) {
		return result
	}
	var envelope struct {
		Success bool    `json:"success"`
		Code    *string `json:"code"`
		Output  *struct {
			Total  *int `json:"total"`
			Page   *int `json:"page_no"`
			Size   *int `json:"page_size"`
			Models []struct {
				ID           string   `json:"model"`
				Capabilities []string `json:"capabilities"`
				Modalities   struct {
					Input  []string `json:"request_modality"`
					Output []string `json:"response_modality"`
				} `json:"inference_metadata"`
			} `json:"models"`
		} `json:"output"`
	}
	violations, e := strictjson.UnmarshalStrict(raw, &envelope, strictjson.DisallowDuplicateFields)
	o := envelope.Output
	if e != nil || len(violations) > 0 || !envelope.Success || envelope.Code != nil || o == nil ||
		o.Total == nil || *o.Total < 0 || *o.Total > 1000000 || o.Page == nil || *o.Page != page ||
		o.Size == nil || *o.Size != platformBailianDirectoryPageSize || o.Models == nil || len(o.Models) > platformBailianDirectoryPageSize ||
		len(o.Models) > 0 && (page-1)*platformBailianDirectoryPageSize+len(o.Models) > *o.Total {
		return result
	}
	seen := make(map[string]bool, len(o.Models))
	models := []string{}
	for _, item := range o.Models {
		if !aicapability.ValidRegisteredPlainChatModel(item.ID) || strings.Contains(item.ID, key) {
			return result
		}
		text := slices.Contains(item.Capabilities, "TG")
		if d.abilities == nil && !text || seen[item.ID] {
			continue
		}
		if d.abilities != nil {
			input, output := item.Modalities.Input, item.Modalities.Output
			canWrite := len(output) == 0 || slices.Contains(output, "Text")
			readImage := slices.Contains(input, "Image")
			gen := slices.Contains(item.Capabilities, "IG") && (len(output) == 0 || slices.Contains(output, "Image"))
			abilities := directoryAbilities(text && canWrite, slices.Contains(item.Capabilities, "VU") && canWrite && (len(input) == 0 || readImage),
				gen && (len(input) == 0 || slices.Contains(input, "Text")), gen && readImage)
			if len(abilities) == 0 {
				continue
			}
			d.abilities[item.ID] = abilities
		}
		seen[item.ID] = true
		models = append(models, item.ID)
	}
	result.HasMore = page*platformBailianDirectoryPageSize < *o.Total
	result.Models = models
	result.Status = "listed"
	if len(models) == 0 {
		result.Status = "empty"
	}
	return result
}
