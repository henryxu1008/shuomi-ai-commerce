package routeconfiguration

import (
	"context"
	"slices"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

type DirectoryRate struct {
	Currency string `json:"currency"`
	Input    int64  `json:"inputText"`
	Output   int64  `json:"outputText"`
	Cached   int64  `json:"cachedInputText,omitempty"`
}
type ImagePrice struct {
	Ability     string `json:"ability"`
	Currency    string `json:"currency"`
	InputText   int64  `json:"inputText,omitempty"`
	InputImage  int64  `json:"inputImage,omitempty"`
	OutputText  int64  `json:"outputText,omitempty"`
	OutputImage int64  `json:"outputImage,omitempty"`
	ImageMicros int64  `json:"imageMicros,omitempty"`
}

func imagePrice(p ai.PresetImage) ImagePrice {
	r := p.Rates
	return ImagePrice{p.Ability, p.Currency(), r.InputText, r.InputImage, r.OutputText, r.OutputImage, r.OutputImagePerItem}
}

type DirectoryEntry struct {
	ImagePrices []ImagePrice              `json:"imagePrices,omitempty"`
	ImageTokens *testrates.ImageTokenRate `json:"imageTokens,omitempty"`
	Model       string                    `json:"model"`
	Rate        *DirectoryRate            `json:"rate,omitempty"`
	Abilities   []string                  `json:"abilities,omitempty"`
	ImageMicros int64                     `json:"imageMicros,omitempty"`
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
	return s.textDirectory(ctx, op, conn, rev, page, authorize, false, false)
}
func (s *PlatformChannels) OwnedTextDirectory(ctx context.Context, op PlatformOpenAITextProbeOperator, conn string, rev int64, page int, authorize func(context.Context) bool) (TextDirectoryResult, error) {
	return s.textDirectory(ctx, op, conn, rev, page, authorize, true, false)
}
func (s *PlatformChannels) OwnedCommerceActionDirectory(ctx context.Context, op PlatformOpenAITextProbeOperator, conn string, rev int64, page int, authorize func(context.Context) bool) (TextDirectoryResult, error) {
	return s.textDirectory(ctx, op, conn, rev, page, authorize, true, true)
}
func (s *PlatformChannels) textDirectory(ctx context.Context, op PlatformOpenAITextProbeOperator, conn string, rev int64, page int, authorize func(context.Context) bool, owned, commerceOwned bool) (TextDirectoryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	result := TextDirectoryResult{Status: "unavailable", Models: []DirectoryEntry{}, CheckedAt: time.Now().UTC()}
	if page > 0 {
		result.Page = page
		result.HasMore = new(bool)
	}
	p := s.TextTests
	tenant := credential.PlatformOwner
	if owned {
		tenant = op.Organization
	}
	allowed := func(c context.Context) bool {
		if commerceOwned {
			return owned && s.ownedCommerceTestActor(c, op, authorize)
		}
		if owned {
			return s.ownedTestActor(c, op, authorize)
		}
		return p != nil && s.PresetEnterpriseOrganization() != "" && op == p.cfg.Operator && s.openAIProbeActor(op, authorize, c)
	}
	if !allowed(ctx) {
		return result, ErrModelQueryForbidden
	}
	if !credential.IsRegisteredConnection(conn) || rev <= 0 || page < 0 || page > PlatformBailianDirectoryMaxPage || s.Catalog == nil || s.Catalog.Managed == nil {
		return result, credential.ErrInvalid
	}
	owner := s.Catalog.Managed
	reg, e := owner.Registrations.Registration(ctx, tenant, conn)
	if e != nil || reg.ConnectionID != conn || reg.OrganizationID != tenant || reg.Revision <= 0 {
		return result, credential.ErrConflict
	}
	if commerceOwned && reg.Template != credential.OfficialMiniTemplate {
		return result, credential.ErrConflict
	}
	m, e := owner.Metadata.Metadata(ctx, tenant, conn)
	currentAccount := func() bool {
		if commerceOwned {
			return s.commerceActionAccount(reg, m)
		}
		if owned {
			return s.ownedAccount(reg, m, time.Now())
		}
		return p.cfg.unifiedAccount(m, time.Now())
	}
	if e != nil || m.OrganizationID != tenant || m.ConnectionID != conn || m.Revision != rev || !reg.Matches(m) || !currentAccount() {
		return result, credential.ErrConflict
	}
	bailian := reg.Template == providerpreset.PlatformBailianTextSetup || owned && reg.Template == credential.EnterpriseBailianCatalog
	globalImage := owned && m.OwnedGRSaiImageAccount()
	if bailian != (page > 0) || !bailian && reg.Template != credential.OfficialMiniTemplate && !s.presetEnabled(reg.Template) && !globalImage {
		return result, credential.ErrInvalid
	}
	live := func(c context.Context) bool {
		if s.TextTests != p || !allowed(c) || !currentAccount() {
			return false
		}
		now, e := owner.Metadata.Metadata(c, tenant, conn)
		if e != nil || now != m {
			return false
		}
		current, e := owner.Registrations.Registration(c, tenant, conn)
		return e == nil && current == reg
	}
	slot := m.Provider
	if owned {
		slot = tenant + "\x00" + m.Provider
	}
	token, _ := p.directories.LoadOrStore(slot, &officialModelDirectory{})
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
	abilities := map[string][]string{}
	if m.Provider == "minimax" || globalImage {
		result.Status = "unsupported"
	} else {
		var secret credential.Secret
		if commerceOwned {
			secret, e = p.resolveOwnedCommerceAction(ctx, m)
		} else if owned {
			secret, e = p.resolveOwned(ctx, m)
		} else if bailian {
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
			directory := platformBailianDirectory{transport: p.transport, abilities: abilities}
			base := m.BaseURL
			if owned {
				base = ownedInferenceBase(m)
			}
			out := directory.read(read, base, secret.APIKey, page)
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
				if owned {
					tr = p.ownedTransport()
					if tr == nil {
						return result, credential.ErrUnavailable
					}
				}
			}
			ids, result.Status = readUnifiedDirectory(read, tr, m.Provider, secret.APIKey, abilities)
		}
		cancelRead()
	}
	if !live(ctx) {
		return result, ErrModelQueryForbidden
	}
	if result.Status == "unsupported" && !globalImage && s.presetEnabled(reg.Template) {
		sent = true
		ids = p.rates.PublicModels(ctx, m.Provider, live)
		if len(ids) > 0 {
			result.Public = true
			result.Status = "listed"
		}
	}
	result.Truncated = result.Status == "partial"
	var rates map[string]testrates.Observation
	if !globalImage {
		rates = p.rates.Preview(ctx, m.Provider, ids, live)
	}
	// Use the same endpoint evidence as the account and detail views. A
	// directory refresh must not broaden a previously verified tariff.
	var openAIImages map[string]DirectoryHint
	if m.Provider == "openai" {
		var candidates []string
		for model, rate := range rates {
			if rate.ImageCandidate {
				candidates = append(candidates, model)
			}
		}
		openAIImages = p.rates.LocalAbilities(ctx, m.Provider, candidates)
	}
	images := map[string][]ImagePrice{}
	if ai.PresetImageProvider(m.Provider) && (result.Status == "listed" || result.Status == "partial" || result.Status == "empty" || result.Status == "unsupported") {
		for _, entry := range p.rates.ImageListings(ctx, m.Provider, live) {
			exists := slices.Contains(ids, entry.Model)
			if !exists {
				if !globalImage && !result.Public && m.Provider != "openrouter" && m.Provider != "grsai" && m.Provider != "minimax" && m.Provider != "volcengine" && m.Provider != "zhipu" {
					continue
				}
				if len(ids) >= 4096 {
					result.Truncated = true
					continue
				}
				ids = append(ids, entry.Model)
				result.Public = true
				if result.Status == "empty" || result.Status == "unsupported" {
					result.Status = "listed"
				}
			}
			if m.Provider == "openrouter" {
				prev := abilities[entry.Model]
				abilities[entry.Model] = directoryAbilities(slices.Contains(prev, "text"), slices.Contains(prev, "vision"), entry.Hint.Generation, entry.Hint.Editing)
			}
			for _, plan := range []ai.PresetImage{entry.Generation, entry.Editing} {
				if plan.Valid() {
					images[entry.Model] = append(images[entry.Model], imagePrice(plan))
					if !slices.Contains(abilities[entry.Model], plan.Ability) {
						abilities[entry.Model] = append(abilities[entry.Model], plan.Ability)
					}
				}
			}
		}
	}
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
		row := DirectoryEntry{Model: model, Abilities: abilities[model], ImagePrices: images[model]}
		if r, found := rates[model]; found && r.Provider == m.Provider && r.Model == model {
			if m.Provider == "openai" && r.ImageCandidate {
				if h := openAIImages[model]; h.Generation || h.Editing {
					row.ImageTokens = &r.ImageTokens
					row.Abilities = directoryAbilities(false, false, h.Generation, h.Editing)
				}
			} else if bailian && r.ImageMicros > 0 && (slices.Contains(row.Abilities, "generation") || slices.Contains(row.Abilities, "editing")) {
				row.ImageMicros = r.ImageMicros
				row.Abilities = []string{"generation", "editing"}
			} else if r.Input > 0 && r.Output > 0 && (len(row.Abilities) == 0 || slices.Contains(row.Abilities, "text") || slices.Contains(row.Abilities, "vision")) {
				row.Rate = &DirectoryRate{currency, r.Input, r.Output, r.Cached}
				if len(row.Abilities) == 0 {
					row.Abilities = []string{"text"}
				}
			}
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
		if len(a.ImagePrices) > 0 && len(b.ImagePrices) == 0 {
			return -1
		}
		if len(b.ImagePrices) > 0 && len(a.ImagePrices) == 0 {
			return 1
		}
		if (a.Rate != nil || a.ImageMicros > 0 || a.ImageTokens != nil) && b.Rate == nil && b.ImageMicros == 0 && b.ImageTokens == nil {
			return -1
		}
		if a.Rate == nil && a.ImageMicros == 0 && a.ImageTokens == nil && (b.Rate != nil || b.ImageMicros > 0 || b.ImageTokens != nil) {
			return 1
		}
		return 0
	})
	result.CheckedAt = time.Now().UTC()
	return result, nil
}
