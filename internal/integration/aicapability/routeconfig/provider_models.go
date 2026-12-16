package routeconfiguration

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	strictjson "sigs.k8s.io/json"
)

type ProviderResult struct {
	Status     string     `json:"status"`
	CheckedAt  time.Time  `json:"checkedAt"`
	RetryAfter *time.Time `json:"retryAfter,omitempty"`
	Models     []string   `json:"models,omitempty"`
}

// LocalProviderCheck has no secret reader or outbound transport.
func (r *ManagedDefinitions) LocalProviderCheck() *ModelQuery {
	if r == nil {
		return nil
	}
	return &ModelQuery{managed: r, metadata: r.Metadata}
}
func (q *ModelQuery) DirectoryAvailable(template string) bool {
	return q != nil && q.directory != nil && (template == credential.OfficialMiniTemplate || template == credential.OpenAIResponsesTemplate)
}

// InspectProvider never uses the single-model query transport for discovery.
func (q *ModelQuery) InspectProvider(ctx context.Context, org, id string, revision int64, list bool, authorized func(context.Context) bool) (ProviderResult, error) {
	var zero ProviderResult
	if q == nil || q.managed == nil || q.managed.Registrations == nil || q.metadata == nil {
		return zero, credential.ErrUnavailable
	}
	if !credential.ValidID(org) || !credential.IsRegisteredConnection(id) || revision <= 0 {
		return zero, credential.ErrInvalid
	}
	if authorized == nil || ctx.Err() != nil || !authorized(ctx) {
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
		if reg.OrganizationID != org || reg.ConnectionID != id || row.OrganizationID != org || row.ConnectionID != id || row.Revision != revision {
			return reg, row, credential.ErrConflict
		}
		return reg, row, nil
	}
	reg, row, err := read()
	if err != nil {
		return zero, err
	}
	recheck := func() error {
		fresh, meta, err := read()
		if err != nil {
			return err
		}
		if fresh != reg || meta != row {
			return credential.ErrConflict
		}
		if ctx.Err() != nil || !authorized(ctx) {
			return ErrModelQueryForbidden
		}
		return nil
	}
	result := ProviderResult{Status: "configured", CheckedAt: time.Now().UTC()}
	switch {
	case !reg.Matches(row):
		result.Status = "mismatch"
	case !row.Enabled:
		result.Status = "disabled"
	case !row.KeyPresent:
		result.Status = "missing-key"
	case !list:
		if org != credential.PlatformOwner && !q.managed.Supports(org, reg.Template) || org == credential.PlatformOwner && !isPlatformResponsesTemplate(reg.Template) {
			result.Status = "metadata-only"
		}
	case !q.DirectoryAvailable(reg.Template):
		result.Status = "unsupported"
	default:
		secret, err := q.secrets.Resolve(ctx, org, id, row.Reference)
		if err != nil || secret.Metadata != row || strings.TrimSpace(secret.APIKey) == "" {
			return zero, credential.ErrConflict
		}
		if err = recheck(); err != nil {
			return zero, err
		}
		result = q.readDirectory(ctx, secret.APIKey)
	}
	if err = recheck(); err != nil {
		return zero, err
	}
	return result, nil
}

const directoryLimit = 256 << 10

var directoryModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func (q *ModelQuery) readDirectory(ctx context.Context, key string) ProviderResult {
	ctx, cancel := context.WithTimeout(ctx, modelQueryDeadline)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, openAIQueryBase+"/models", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := q.directory.RoundTrip(req)
	result := ProviderResult{Status: "unavailable", CheckedAt: time.Now().UTC()}
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			result.Status = "timeout"
		}
		return result
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		result.Status = "denied"
	case 429:
		result.Status = "throttled"
		result.RetryAfter = modelQueryRetryAfter(resp.Header.Get("Retry-After"), result.CheckedAt)
	case 200:
		raw, err := io.ReadAll(io.LimitReader(resp.Body, directoryLimit+1))
		result.CheckedAt = time.Now().UTC()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			result.Status = "timeout"
			return result
		}
		result.Status = "unconfirmed"
		if err != nil || len(raw) > directoryLimit || !utf8.Valid(raw) {
			return result
		}
		var page struct {
			Object string `json:"object"`
			Data   []struct {
				ID string `json:"id"`
			} `json:"data"`
			More any `json:"has_more"`
		}
		page.More = false
		violations, err := strictjson.UnmarshalStrict(raw, &page, strictjson.DisallowDuplicateFields)
		more, valid := page.More.(bool)
		if err != nil || len(violations) != 0 || page.Object != "list" || !valid || page.Data == nil || len(page.Data) > 1024 {
			return result
		}
		seen := map[string]bool{}
		var models []string
		for _, item := range page.Data {
			if !directoryModelID.MatchString(item.ID) || strings.Contains(item.ID, key) {
				return result
			}
			if !seen[item.ID] {
				seen[item.ID] = true
				models = append(models, item.ID)
			}
		}
		result.Models = models
		switch {
		case more:
			result.Status = "partial"
		case len(models) == 0:
			result.Status = "empty"
		default:
			result.Status = "listed"
		}
	}
	return result
}
