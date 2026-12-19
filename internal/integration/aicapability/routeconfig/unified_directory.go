package routeconfiguration

import (
	"context"
	"slices"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

type DirectoryRate struct {
	Currency string `json:"currency"`
	Input    int64  `json:"inputText"`
	Output   int64  `json:"outputText"`
	Cached   int64  `json:"cachedInputText,omitempty"`
}
type DirectoryEntry struct {
	Model string         `json:"model"`
	Rate  *DirectoryRate `json:"rate,omitempty"`
}
type TextDirectoryResult struct {
	Status    string           `json:"status"`
	CheckedAt time.Time        `json:"checkedAt"`
	Models    []DirectoryEntry `json:"models"`
	Public    bool             `json:"public,omitempty"`
	Truncated bool             `json:"truncated,omitempty"`
	Page      int              `json:"page,omitempty"`
	HasMore   *bool            `json:"hasMore,omitempty"`
}

func (s *PlatformChannels) TextDirectory(ctx context.Context, op PlatformOpenAITextProbeOperator, conn string, rev int64, page int, authorize func(context.Context) bool) (TextDirectoryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	result := TextDirectoryResult{Status: "unavailable", Models: []DirectoryEntry{}, CheckedAt: time.Now().UTC()}
	if page > 0 {
		result.Page = page
		result.HasMore = new(bool)
	}
	p := s.TextTests
	if p == nil || s.PresetEnterpriseOrganization() == "" || op != p.cfg.Operator || !s.openAIProbeActor(op, authorize, ctx) {
		return result, ErrModelQueryForbidden
	}
	if !credential.IsRegisteredConnection(conn) || rev <= 0 || page < 0 || page > PlatformBailianDirectoryMaxPage || s.Catalog == nil || s.Catalog.Managed == nil {
		return result, credential.ErrInvalid
	}
	owner := s.Catalog.Managed
	reg, e := owner.Registrations.Registration(ctx, credential.PlatformOwner, conn)
	if e != nil || reg.ConnectionID != conn || reg.OrganizationID != credential.PlatformOwner || reg.Revision <= 0 {
		return result, credential.ErrConflict
	}
	m, e := owner.Metadata.Metadata(ctx, credential.PlatformOwner, conn)
	if e != nil || m.ConnectionID != conn || m.Revision != rev || !reg.Matches(m) || !p.cfg.unifiedAccount(m, time.Now()) {
		return result, credential.ErrConflict
	}
	bailian := reg.Template == providerpreset.PlatformBailianTextSetup
	if bailian != (page > 0) || !bailian && reg.Template != credential.OfficialMiniTemplate && !s.presetEnabled(reg.Template) {
		return result, credential.ErrInvalid
	}
	live := func(c context.Context) bool {
		if s.TextTests != p || !s.openAIProbeActor(op, authorize, c) || !p.cfg.unifiedAccount(m, time.Now()) {
			return false
		}
		now, e := owner.Metadata.Metadata(c, credential.PlatformOwner, conn)
		if e != nil || now != m {
			return false
		}
		current, e := owner.Registrations.Registration(c, credential.PlatformOwner, conn)
		return e == nil && current == reg
	}
	token, _ := p.directories.LoadOrStore(m.Provider, &officialModelDirectory{})
	scheduler := token.(*officialModelDirectory)
	if ok, _ := scheduler.begin(time.Now()); !ok {
		result.Status = "rate-limited"
		return result, nil
	}
	sent := false
	defer func() { scheduler.finish(ProviderResult{}, sent) }()
	if !live(ctx) {
		return result, ErrModelQueryForbidden
	}
	var ids []string
	if m.Provider == "minimax" {
		result.Status = "unsupported"
	} else {
		var secret credential.Secret
		if bailian {
			reader, ok := p.secrets.(PlatformBailianDirectorySecrets)
			if !ok {
				return result, credential.ErrUnavailable
			}
			secret, e = reader.ResolvePlatformBailianDirectory(ctx, m)
		} else {
			secret, e = p.resolve(ctx, m)
		}
		if e != nil || secret.Metadata != m || secret.APIKey == "" {
			return result, credential.ErrUnavailable
		}
		if !live(ctx) {
			return result, ErrModelQueryForbidden
		}
		sent = true
		read, cancelRead := context.WithTimeout(ctx, 7*time.Second)
		if bailian {
			directory := platformBailianDirectory{transport: p.transport}
			out := directory.read(read, m.BaseURL, secret.APIKey, page)
			result.Status, ids = out.Status, out.Models
			*result.HasMore = out.HasMore
			switch result.Status {
			case "authentication-rejected":
				result.Status = "invalid-key"
			case "throttled":
				result.Status = "rate-limited"
			case "timeout", "unconfirmed":
				result.Status = "unavailable"
			}
		} else {
			tr := p.transport
			if s.presetEnabled(reg.Template) {
				tr = p.presetTransport
			}
			ids, result.Status = readUnifiedDirectory(read, tr, m.Provider, secret.APIKey)
		}
		cancelRead()
	}
	if !live(ctx) {
		return result, ErrModelQueryForbidden
	}
	if result.Status == "unsupported" && s.presetEnabled(reg.Template) {
		sent = true
		ids = p.rates.PublicModels(ctx, m.Provider, live)
		if len(ids) > 0 {
			result.Public = true
			result.Status = "listed"
		}
	}
	result.Truncated = result.Status == "partial"
	rates := p.rates.Preview(ctx, m.Provider, ids, live)
	if !live(ctx) {
		return result, ErrModelQueryForbidden
	}
	currency := "USD"
	if bailian {
		currency = "CNY"
	} else if profile, ok := providerpreset.PlatformTextProfile(reg.Template); ok {
		currency = profile.Currency
	}
	for _, model := range ids {
		if !ai.ValidRegisteredPlatformTextModel(model) {
			continue
		}
		row := DirectoryEntry{Model: model}
		if r, found := rates[model]; found && r.Provider == m.Provider && r.Model == model && r.Input > 0 && r.Output > 0 {
			row.Rate = &DirectoryRate{currency, r.Input, r.Output, r.Cached}
		} else if m.Provider == "openai" {
			// A new name must appear in the official rate sheet or the public
			// evidence list; never expose a private fine-tune or send its name out.
			if _, known := publicDirectoryIDs[model]; !known {
				continue
			}
		}
		result.Models = append(result.Models, row)
	}
	if len(result.Models) == 0 && (result.Status == "listed" || result.Status == "partial") {
		result.Status = "empty"
	}
	slices.SortStableFunc(result.Models, func(a, b DirectoryEntry) int {
		if a.Rate != nil && b.Rate == nil {
			return -1
		}
		if a.Rate == nil && b.Rate != nil {
			return 1
		}
		return 0
	})
	result.CheckedAt = time.Now().UTC()
	return result, nil
}
