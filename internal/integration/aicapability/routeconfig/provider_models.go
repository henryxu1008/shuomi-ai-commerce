package routeconfiguration

import (
	"context"
	_ "embed"
	"errors"
	"io"
	"mime"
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

// InspectProvider never uses the single-model query transport for discovery.
func (q *ModelQuery) InspectProvider(ctx context.Context, viewer, org, id string, revision int64, list bool, authorized func(context.Context) bool) (ProviderResult, error) {
	var zero ProviderResult
	if q == nil || q.managed == nil || q.managed.Registrations == nil || q.metadata == nil {
		return zero, credential.ErrUnavailable
	}
	if !credential.ValidID(viewer) || !credential.ValidID(org) || !credential.IsRegisteredConnection(id) || revision <= 0 {
		return zero, credential.ErrInvalid
	}
	if ctx == nil || authorized == nil || ctx.Err() != nil || !authorized(ctx) {
		return zero, ErrModelQueryForbidden
	}
	directory := q.directoryForOwner(org)
	if list && !directory.matches(viewer, org, id) {
		return ProviderResult{Status: "unsupported", CheckedAt: time.Now().UTC()}, nil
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
	case reg.Template != directory.grant.Template || row.BaseURL != credential.OfficialOpenAIBaseURL:
		result.Status = "unsupported"
	case row.Revision != directory.grant.Revision:
		result.Status = "unsupported"
		if directory.grant.Scope == "platform" {
			result.Status = "directory-authorization-stale"
		}
	default:
		return directory.inspect(ctx, row, recheck)
	}
	if err = recheck(); err != nil {
		return zero, err
	}
	return result, nil
}

func (d *officialModelDirectory) inspect(ctx context.Context, row credential.Metadata, recheck func() error) (ProviderResult, error) {
	var zero ProviderResult
	if err := recheck(); err != nil {
		return zero, err
	}
	now := time.Now().UTC()
	ok, retry := d.begin(now)
	if !ok {
		return ProviderResult{Status: "throttled", CheckedAt: now, RetryAfter: retry}, nil
	}
	sent := false
	result := zero
	// Keep a single directory request in flight through the last live check.
	defer func() { d.finish(result, sent) }()
	secret, err := d.secrets.Resolve(ctx, row.OrganizationID, row.ConnectionID, row.Reference)
	if err != nil || secret.Metadata != row || strings.TrimSpace(secret.APIKey) == "" {
		return zero, credential.ErrConflict
	}
	if err = recheck(); err != nil {
		return zero, err
	}
	sent = true
	result = d.readDirectory(ctx, secret.APIKey)
	if err = recheck(); err != nil {
		return zero, err
	}
	return result, nil
}

const directoryLimit = 256 << 10

// Publication evidence, 2026-12-16. One row per official page:
// https://developers.openai.com/api/docs/models/<first field>, followed
// only by snapshot IDs explicitly documented there. Ownership alone is
// not evidence of publication. This catalog conveys NO right to infer,
// select or execute a model, and never records an account response.
//
//go:embed openai_public_models.txt
var openAIPublicationEvidence string

var publicDirectoryIDs = func() map[string]struct{} {
	ids := make(map[string]struct{})
	for _, id := range strings.Fields(openAIPublicationEvidence) {
		ids[id] = struct{}{}
	}
	return ids
}()

var directoryModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func (d *officialModelDirectory) readDirectory(ctx context.Context, key string) ProviderResult {
	ctx, cancel := context.WithTimeout(ctx, modelQueryDeadline)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, openAIQueryBase+"/models", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := d.transport.RoundTrip(req)
	result := ProviderResult{Status: "unavailable", CheckedAt: time.Now().UTC()}
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			result.Status = "timeout"
		} else if d.grant.Scope == "platform" {
			result.Status = "directory-network-error"
		}
		return result
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		result.Status = "denied"
		if d.grant.Scope == "platform" {
			result.Status = "directory-permission-denied"
			if resp.StatusCode == http.StatusUnauthorized {
				result.Status = "directory-authentication-rejected"
			}
		}
	case 429:
		result.Status = "throttled"
		result.RetryAfter = directoryRetryAfter(resp.Header.Get("Retry-After"), result.CheckedAt)
	case 200:
		result.Status = "unconfirmed"
		mediaType, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if err != nil || len(resp.Header.Values("Content-Type")) != 1 || mediaType != "application/json" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
			return result
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, directoryLimit+1))
		result.CheckedAt = time.Now().UTC()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			result.Status = "timeout"
			return result
		}
		if err != nil || len(raw) > directoryLimit || !utf8.Valid(raw) {
			return result
		}
		var page struct {
			Object string `json:"object"`
			Data   []struct {
				ID     string `json:"id"`
				Object string `json:"object"`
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
			if item.Object != "model" || strings.HasPrefix(strings.ToLower(item.ID), "ft:") {
				continue
			}
			if !directoryModelID.MatchString(item.ID) || strings.Contains(item.ID, key) {
				return result
			}
			// OpenAI documents owned_by as the owning organization, not a
			// publication flag. Only the exact, independently verified ID is
			// used here; ownership and other response metadata are not retained.
			if _, published := publicDirectoryIDs[item.ID]; published && !seen[item.ID] {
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
