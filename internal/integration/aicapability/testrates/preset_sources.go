package testrates

import (
	"context"
	"crypto/sha256"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

var presetVendors = []string{"deepseek", "anthropic", "google", "volcengine", "moonshot", "zhipu", "minimax", "siliconflow", "openrouter", "grsai"}

const routerPrefix = "https://openrouter.ai/api/v1/models/"

var routerSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*/[a-zA-Z0-9][a-zA-Z0-9._-]{0,111}$`)
var publicModelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_/-]*(\.[a-zA-Z0-9_/-]+)*$`)

func allowedDocumentHost(host string) bool {
	if host == "docs.siliconflow.cn" {
		return true
	}
	if host == "developers.openai.com" || host == "help.aliyun.com" {
		return true
	}
	for _, p := range presetVendors {
		u, e := url.Parse(providerpreset.OfficialTextPriceURL(p))
		if e == nil && u.Host == host {
			return true
		}
	}
	return false
}
func allowedPresetSource(target string) bool {
	if target == siliconImageDoc || target == routerImageURL || target == kimiModelList || target == miniMatrix || target == geminiModels {
		return true
	}
	if rest, ok := strings.CutPrefix(target, routerImageURL+"/"); ok {
		id, valid := strings.CutSuffix(rest, "/endpoints")
		return valid && len(id) <= 128 && routerSlug.MatchString(id)
	}
	for _, p := range presetVendors {
		if target != "" && (providerpreset.OfficialTextPriceURL(p) == target || publicIDSource(p) == target) {
			return true
		}
	}
	id, ok := strings.CutPrefix(target, routerPrefix)
	if !ok {
		return false
	}
	id, ok = strings.CutSuffix(id, "/endpoints")
	return ok && len(id) <= 128 && routerSlug.MatchString(id)
}
func documentType(target string) string {
	if target == siliconImageDoc || target == kimiModelList {
		return "text/html"
	}
	if target == routerImageURL || strings.HasPrefix(target, routerImageURL+"/") {
		return "application/json"
	}
	switch target {
	case providerpreset.OfficialTextPriceURL("moonshot"), providerpreset.OfficialTextPriceURL("siliconflow"), providerpreset.OfficialTextPriceURL("deepseek"), providerpreset.OfficialTextPriceURL("grsai"):
		return "text/html"
	case providerpreset.OfficialTextPriceURL("openrouter"):
		return "application/json"
	}
	if strings.HasPrefix(target, routerPrefix) {
		return "application/json"
	}
	return "text/markdown"
}

type schedule struct {
	rows       map[string]Observation
	hints      map[string]DirectoryHint
	seen       map[string]bool
	before     time.Time
	candidates []string
}

// DirectoryHint is for display only. It cannot supply a price, endpoint,
// permission, successful test or entry in the selectable model directory.
type DirectoryHint struct {
	Text, Vision, Generation, Editing bool
}

func (c *Catalog) PublicHint(ctx context.Context, provider, model string, allow func(context.Context) bool) (DirectoryHint, string) {
	if c == nil || provider == "openai" || provider == "bailian" || providerpreset.OfficialTextPriceURL(provider) == "" || !validPublicID(model) {
		return DirectoryHint{}, "unsupported-protocol"
	}
	if allow == nil || !allow(ctx) {
		return DirectoryHint{}, "account-changed"
	}
	b := c.books[provider]
	if b == nil || !b.fetching.TryLock() {
		return DirectoryHint{}, "price-unavailable"
	}
	defer b.fetching.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// Only the fixed public index is read. Never send an account model ID.
	if _, why := c.loadPublic(ctx, b, provider, allow); why != "" {
		return DirectoryHint{}, why
	}
	if ctx.Err() != nil || !allow(ctx) {
		return DirectoryHint{}, "account-changed"
	}
	if needsVisionCompanion(provider, b.public[model]) {
		if why := c.supplementVision(ctx, b, provider, allow); why != "" {
			return DirectoryHint{}, why
		}
	}
	return c.LocalAbilities(ctx, provider, []string{model})[model], ""
}

func validPublicID(model string) bool {
	return len(model) <= 128 && publicModelID.MatchString(model) && !strings.Contains(model, "//") && !strings.HasSuffix(model, "/")
}
func (s *schedule) put(model string, input, output, cached, limit int64) {
	if s.seen[model] {
		delete(s.rows, model)
		return
	}
	s.seen[model] = true
	if !validPublicID(model) || limit < 4096 || limit > untieredInputLimit || input <= 0 || output <= 0 || input > 1e12 || output > 1e12 || cached < 0 || cached > input {
		return
	}
	s.rows[model] = Observation{Price: Price{Model: model, Input: input, Output: output, Cached: cached}, EnterpriseMaxInput: limit}
}

// Call only when the exact tariff's unit includes image input. A directory
// hint by itself never reaches this path.
func (s *schedule) admitVision(id string) {
	row, ok := s.rows[id]
	if !ok {
		return
	}
	row.VisionInput = true
	s.rows[id] = row
	if s.hints != nil {
		s.hints[id] = s.hints[id].Merge(DirectoryHint{Text: true, Vision: true})
	}
}

func parseSchedule(provider string, doc []byte, start time.Time) schedule {
	s := schedule{rows: map[string]Observation{}, seen: map[string]bool{}, hints: map[string]DirectoryHint{}}
	switch provider {
	case "moonshot":
		s.kimi(string(doc))
	case "zhipu", "anthropic", "minimax":
		s.markdown(provider, string(doc))
	case "google":
		s.gemini(string(doc), start)
	case "deepseek":
		s.deepseek(doc, start)
	case "volcengine":
		s.ark(string(doc))
	case "grsai", "siliconflow":
		s.console(provider, doc)
	case "openrouter":
		s.router(doc)
	}
	return s
}

// Preview makes a bounded anonymous bulk request. A directory lookup never
// attests an OpenAI snapshot or an OpenRouter endpoint for paid execution.
func (c *Catalog) Preview(ctx context.Context, provider string, models []string, allow func(context.Context) bool) map[string]Observation {
	out := map[string]Observation{}
	if len(models) == 0 || len(models) > 4096 {
		return out
	}
	b := c.books[provider]
	if b == nil || allow == nil || !allow(ctx) || !b.fetching.TryLock() {
		return out
	}
	defer b.fetching.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if provider != "openai" && provider != "bailian" {
		rows, why := c.loadPublic(ctx, b, provider, allow)
		if why != "" || ctx.Err() != nil || !allow(ctx) {
			return out
		}
		for _, id := range models {
			if v, ok := rows[id]; ok && !v.visionOnly {
				out[id] = v
			}
		}
		return out
	}
	source, limit := openAIURL, int64(256<<10)
	if provider == "bailian" {
		source = bailianURL
		limit = 2 << 20
	}
	start := c.now().UTC()
	doc, why := c.fetch(ctx, source, limit, allow)
	if why != "" {
		return out
	}
	digest := sha256.Sum256(doc)
	b.keepSheet(doc, start, digest)
	var md openAIDoc
	var imageCandidates map[string]ImageTokenRate
	var tabs []bailianTab
	var visionTabs []bailianTab
	var images map[string]int64
	if provider == "openai" {
		md = parseOpenAI(doc)
		imageCandidates = openAIImageCandidates(doc)
	} else {
		tabs = bailianSheet(doc)
		visionTabs = bailianVisionSheet(doc)
		images = bailianImages(doc)
	}
	seen := map[string]bool{}
	for _, model := range models {
		if ctx.Err() != nil {
			return nil
		}
		if len(model) == 0 || len(model) > 128 || seen[model] {
			continue
		}
		seen[model] = true
		var scope priceScope
		var p Price
		var ok bool
		if provider == "openai" {
			if !openAISlug.MatchString(model) {
				continue
			}
			if tokens, found := imageCandidates[model]; found {
				out[model] = Observation{Price: Price{Provider: provider, Model: model}, ImageCandidate: true, ImageTokens: tokens, Source: source, PublicModel: model, Document: digest, Until: start.Add(time.Minute)}
				continue
			}
			p, ok = scope.openAIRow(md, model)
		} else {
			if amount := images[model]; amount > 0 {
				out[model] = Observation{Price: Price{Provider: provider, Model: model}, ImageMicros: amount, Source: source, PublicModel: model, Document: digest, Until: start.Add(time.Minute)}
				continue
			}
			p, ok = scope.bailianRow(tabs, model)
			if !ok {
				p, ok = scope.bailianRow(visionTabs, model)
			}
		}
		if ok && p.Model == model {
			out[model] = Observation{Price: p, EnterpriseMaxInput: scope.maxInput, EnterpriseSharedMode: scope.sharedMode, Source: source, PublicModel: model, Document: digest, Until: start.Add(time.Minute)}
		}
	}
	if ctx.Err() != nil || !allow(ctx) {
		return nil
	}
	return out
}

// PublicModels exposes public candidates only, never account entitlements.
func (c *Catalog) PublicModels(ctx context.Context, provider string, allow func(context.Context) bool) []string {
	b := c.books[provider]
	if b == nil || providerpreset.OfficialTextPriceURL(provider) == "" || allow == nil || !allow(ctx) || !b.fetching.TryLock() {
		return nil
	}
	defer b.fetching.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	rows, why := c.loadPublic(ctx, b, provider, allow)
	if why != "" || ctx.Err() != nil || !allow(ctx) {
		return nil
	}
	ids := append([]string(nil), b.candidates...)
	for id := range rows {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// A changed companion document invalidates outstanding quotes even when
// the replacement cannot produce a price. Endpoint documents are model-specific.
func (b *book) observeDetail(model string, digest [32]byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, old := range b.commerceRows {
		if (model == "" || model == id) && old.Detail != digest {
			delete(b.commerceRows, id)
		}
	}
	for id, old := range b.rows {
		if old.Preset.Provider == "" && (model == "" || model == old.Model) && old.Detail != digest {
			delete(b.rows, id)
		}
	}
}

// Callers hold fetching. The public cache is separate from verified quotes.
// Only a completed endpoint check can populate Current for OpenRouter.
func (c *Catalog) loadPublic(ctx context.Context, b *book, provider string, allow func(context.Context) bool) (map[string]Observation, string) {
	start := c.now().UTC()
	if b.freshUntil.Sub(start) >= 20*time.Second {
		return b.public, ""
	}
	source := providerpreset.OfficialTextPriceURL(provider)
	if source == "" {
		return nil, "unsupported-protocol"
	}
	doc, why := c.fetch(ctx, source, 4<<20, allow)
	if why != "" {
		return nil, why
	}
	digest := sha256.Sum256(doc)
	b.observeSchedule(provider, source, digest)
	s := parseSchedule(provider, doc, start)
	var detail [32]byte
	if aux := publicIDSource(provider); aux != "" && len(s.rows) != 0 {
		raw, why := c.fetch(ctx, aux, 256<<10, allow)
		if why != "" {
			return nil, why
		}
		detail = sha256.Sum256(raw)
		b.observeSchedule(provider, aux, detail)
		s.bindPublicIDs(provider, raw)
	}
	if len(s.hints) > 4096 {
		s.hints = nil
	}
	if n := len(s.rows) + len(s.candidates); n == 0 && len(s.hints) == 0 || n > 2048 {
		return nil, "price-missing"
	}
	if ctx.Err() != nil || !allow(ctx) {
		return nil, "account-changed"
	}
	until := start.Add(time.Minute)
	if !s.before.IsZero() && s.before.Before(until) {
		until = s.before
	}
	if until.Sub(c.now()) < 20*time.Second {
		return nil, "price-unavailable"
	}
	for id, p := range s.rows {
		p.Provider = provider
		p.Source = source
		p.Document = digest
		p.Detail = detail
		p.PublicModel = id
		if !s.before.IsZero() {
			p.ValidBefore = s.before
		}
		p.Until = until
		if !p.ValidBefore.IsZero() && p.ValidBefore.Before(until) {
			p.Until = p.ValidBefore
			until = p.ValidBefore
		}
		s.rows[id] = p
	}
	if until.Sub(c.now()) < 20*time.Second {
		return nil, "price-unavailable"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.candidates = s.candidates
	b.public = s.rows
	b.visionDetail = [sha256.Size]byte{}
	b.hints = s.hints
	b.freshUntil = until
	return b.public, ""
}
func (c *Catalog) resolvePreset(ctx context.Context, b *book, provider, model, ability string, allow func(context.Context) bool) (Observation, string) {
	rows, why := c.loadPublic(ctx, b, provider, allow)
	if why != "" {
		return Observation{}, why
	}
	companion := needsVisionCompanion(provider, rows[model])
	if ability == "vision" && companion {
		if why := c.supplementVision(ctx, b, provider, allow); why != "" {
			return Observation{}, why
		}
		rows = b.public
	}
	r, ok := rows[model]
	if !ok {
		return Observation{}, "price-missing"
	}
	if ability == "vision" && !r.VisionInput || ability != "vision" && r.visionOnly {
		return Observation{}, "price-missing"
	}
	r.VisionInput = ability == "vision"
	if r.VisionInput && companion {
		r.Detail = b.visionDetail
	}
	if provider == "siliconflow" || provider == "grsai" {
		return Observation{}, "unsupported-protocol"
	}
	if provider == "openrouter" {
		if !routerSlug.MatchString(model) {
			return Observation{}, "price-missing"
		}
		raw, why := c.fetch(ctx, routerPrefix+model+"/endpoints", 512<<10, allow)
		if why != "" {
			return Observation{}, why
		}
		r.Detail = sha256.Sum256(raw)
		b.observeDetail(model, r.Detail)
		if !routerMatches(&r, raw) {
			return Observation{}, "price-missing"
		}
	}
	if ctx.Err() != nil || !allow(ctx) {
		return Observation{}, "account-changed"
	}
	if r.Until.Sub(c.now()) < 20*time.Second {
		return Observation{}, "price-unavailable"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rows[rateKey(model, ability)] = r
	if ability != "vision" {
		b.rememberCommerce(r, c.now())
	}
	return r, ""
}
