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
	"sync"
	"time"
	"unicode/utf8"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	strictjson "sigs.k8s.io/json"
)

// Enterprise catalog access is composed only with the narrow same-owner
// resolver. A platform maintenance grant cannot use this path.
type EnterpriseBailianDirectorySecrets interface {
	ResolveEnterpriseBailianDirectory(context.Context, credential.Metadata) (credential.Secret, error)
}

const BailianDirectoryMaxPage = 100
const bailianDirectoryPageSize = 20

type BailianDirectoryResult struct {
	Status     string     `json:"status"`
	Page       int        `json:"page"`
	HasMore    bool       `json:"hasMore"`
	Models     []string   `json:"models"`
	RetryAfter *time.Time `json:"retryAfter,omitempty"`
}

type enterpriseBailianDirectory struct {
	owner     string
	secrets   EnterpriseBailianDirectorySecrets
	transport http.RoundTripper
	mu        sync.Mutex
	busy      bool
	after     time.Time
}

func (q *ModelQuery) SetEnterpriseBailianDirectory(org string, secrets EnterpriseBailianDirectorySecrets, transport http.RoundTripper) error {
	if q == nil || q.managed == nil || q.managed.Registrations == nil || q.metadata == nil ||
		q.enterpriseBailianDirectory != nil || secrets == nil || !credential.ValidID(org) || org == credential.PlatformOwner {
		return credential.ErrInvalid
	}
	if transport == nil {
		t := governed.NewRegisteredChannelTransport()
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
		t.DisableCompression = true
		t.MaxResponseHeaderBytes = 32 << 10
		transport = t
	}
	q.enterpriseBailianDirectory = &enterpriseBailianDirectory{owner: org, secrets: secrets, transport: transport}
	return nil
}

func (d *enterpriseBailianDirectory) begin(now time.Time) (bool, *time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.after.After(now) {
		t := d.after
		return false, &t
	}
	if d.busy {
		return false, nil
	}
	d.busy = true
	return true, nil
}

func (d *enterpriseBailianDirectory) finish(result BailianDirectoryResult) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.busy = false
	if result.RetryAfter != nil {
		d.after = *result.RetryAfter
	} else if result.Status == "throttled" {
		d.after = time.Now().UTC().Add(time.Second)
	}
}

func (q *ModelQuery) EnterpriseBailianDirectoryTarget(org string, c credential.ManagedConnection) bool {
	if q == nil || q.enterpriseBailianDirectory == nil || q.enterpriseBailianDirectory.owner != org || c.Registration == nil || c.OrganizationID != org {
		return false
	}
	m := (credential.Metadata{OrganizationID: c.OrganizationID, ConnectionID: c.ConnectionID, Provider: c.Provider, Channel: c.Channel,
		Region: c.Region, BaseURL: c.BaseURL, Account: c.Account, Revision: c.Revision, Enabled: c.Enabled, KeyPresent: c.KeyPresent}).WithIdentity()
	return m.EnterpriseBailianCatalogAccount() && c.Registration.Matches(m)
}

func (q *ModelQuery) ListEnterpriseBailianDirectory(ctx context.Context, org, id string, revision int64, page int, authorize func(context.Context) bool) (BailianDirectoryResult, error) {
	var zero BailianDirectoryResult
	if ctx == nil || ctx.Err() != nil || authorize == nil || !authorize(ctx) || org == credential.PlatformOwner {
		return zero, ErrModelQueryForbidden
	}
	if !credential.ValidID(org) || !credential.IsRegisteredConnection(id) || revision <= 0 || revision >= 1<<62 ||
		page < 1 || page > BailianDirectoryMaxPage {
		return zero, credential.ErrInvalid
	}
	if q == nil || q.enterpriseBailianDirectory == nil || q.enterpriseBailianDirectory.owner != org {
		return zero, ErrModelQueryForbidden
	}
	d := q.enterpriseBailianDirectory
	read := func() (credential.Registration, credential.Metadata, error) {
		reg, err := q.managed.Registrations.Registration(ctx, org, id)
		if err != nil {
			return reg, credential.Metadata{}, err
		}
		m, err := q.metadata.Metadata(ctx, org, id)
		if err != nil {
			return reg, m, err
		}
		if m.OrganizationID != org || m.ConnectionID != id || m.Revision != revision || !m.EnterpriseBailianCatalogAccount() || !reg.Matches(m) {
			return reg, m, credential.ErrConflict
		}
		return reg, m, nil
	}
	reg, row, err := read()
	if err != nil {
		return zero, err
	}
	check := func() error {
		if ctx.Err() != nil || !authorize(ctx) {
			return ErrModelQueryForbidden
		}
		a, b, err := read()
		if err != nil {
			return err
		}
		if a != reg || b != row {
			return credential.ErrConflict
		}
		return ctx.Err()
	}
	if err := check(); err != nil {
		return zero, err
	}
	endpoint := enterpriseBailianDirectoryURL(row.BaseURL, page)
	if endpoint == "" {
		return zero, credential.ErrConflict
	}
	if ok, after := d.begin(time.Now().UTC()); !ok {
		return BailianDirectoryResult{Status: "throttled", Page: page, Models: []string{}, RetryAfter: after}, nil
	}
	result := zero
	defer func() { d.finish(result) }()
	secret, err := d.secrets.ResolveEnterpriseBailianDirectory(ctx, row)
	if errors.Is(err, credential.ErrChanged) || errors.Is(err, credential.ErrNotFound) {
		return zero, credential.ErrConflict
	}
	if err != nil {
		return zero, err
	}
	if secret.Metadata != row || strings.TrimSpace(secret.APIKey) == "" {
		return zero, credential.ErrConflict
	}
	if err := check(); err != nil {
		return zero, err
	}
	result = readBailianDirectory(ctx, d.transport, endpoint, secret.APIKey, page)
	if err := check(); err != nil {
		return zero, err
	}
	return result, nil
}

func enterpriseBailianDirectoryURL(base string, page int) string {
	// The address is canonical and derives only from the admitted account.
	const suffix = ".cn-beijing.maas.aliyuncs.com/api/v1"
	workspace, ok := strings.CutSuffix(strings.TrimPrefix(base, "https://"), suffix)
	if !ok || base == "" || credential.EnterpriseBailianCatalogBase(workspace) != base || page < 1 || page > BailianDirectoryMaxPage {
		return ""
	}
	return base + "/models?" + url.Values{"capabilities": {"TG"}, "page_no": {strconv.Itoa(page)}, "page_size": {strconv.Itoa(bailianDirectoryPageSize)}}.Encode()
}

func readBailianDirectory(ctx context.Context, transport http.RoundTripper, endpoint, key string, page int) BailianDirectoryResult {
	result := BailianDirectoryResult{Status: "unavailable", Page: page, Models: []string{}}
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
	response, e := transport.RoundTrip(req)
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
		result.RetryAfter = modelQueryRetryAfter(response.Header.Get("Retry-After"), time.Now().UTC())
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
			} `json:"models"`
		} `json:"output"`
	}
	violations, e := strictjson.UnmarshalStrict(raw, &envelope, strictjson.DisallowDuplicateFields)
	o := envelope.Output
	if e != nil || len(violations) > 0 || !envelope.Success || envelope.Code != nil || o == nil ||
		o.Total == nil || *o.Total < 0 || *o.Total > 1000000 || o.Page == nil || *o.Page != page ||
		o.Size == nil || *o.Size != bailianDirectoryPageSize || o.Models == nil || len(o.Models) > bailianDirectoryPageSize ||
		len(o.Models) > 0 && (page-1)*bailianDirectoryPageSize+len(o.Models) > *o.Total {
		return result
	}
	seen := make(map[string]bool, len(o.Models))
	models := []string{}
	for _, item := range o.Models {
		if !credential.ValidEnterpriseBailianModel(item.ID) || strings.Contains(item.ID, key) {
			return result
		}
		if !slices.Contains(item.Capabilities, "TG") || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		models = append(models, item.ID)
	}
	result.HasMore = page*bailianDirectoryPageSize < *o.Total
	result.Models = models
	result.Status = "listed"
	if len(models) == 0 {
		result.Status = "empty"
	}
	return result
}
