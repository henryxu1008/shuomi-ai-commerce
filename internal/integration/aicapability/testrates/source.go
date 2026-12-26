package testrates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	SourceVersion    = "official-public-v1"
	openAIURL        = "https://developers.openai.com/api/docs/pricing.md"
	bailianURL       = "https://help.aliyun.com/zh/model-studio/model-pricing.md"
	bailianVisionURL = "https://help.aliyun.com/zh/model-studio/text-generation-model.md"
)

// An observation records the verified short test rate and any narrower
// applicability for enterprise publication. Zero max input means test only.
// The price limit is not a model capacity or permission to send.
type Observation struct {
	Preset ai.PresetImage `json:"presetImage,omitzero"`
	Price
	cacheWriteRequired, explicitCacheEligible bool              // For counted commerce only, never Pricing/Card capabilities for ordinary text.
	ConfirmedSnapshot                         string            `json:"-"` // explicit vendor model-page snapshot; ordinary rate fallback remains unchanged.
	CommerceLimits                            OpenAIModelLimits `json:"-"`
	ImageMicros                               int64             `json:"imageMicros,omitempty"` // CNY micros per output image, mutually exclusive with token rates.
	ImageTokens                               ImageTokenRate    `json:"-"`
	ImageCandidate                            bool              `json:"-"` // Public image model, never a text offer.
	EnterpriseMaxInput                        int64
	EnterpriseSharedMode                      bool
	Source, PublicModel                       string
	Document, Detail                          [sha256.Size]byte
	Until                                     time.Time
	ValidBefore                               time.Time // input tariff or schedule boundary when earlier than the default publication lifetime
}

const untieredInputLimit int64 = 1_000_000_000

// Keep a tentative parser result private until the entire observation
// (including the model page and the final authorization check) is valid.
type priceScope struct {
	cacheWriteRequired, cacheWritePair, explicitCacheEligible bool
	shortWrite                                                int64
	modalities                                                openAIModalities
	confirmedSnapshot                                         string
	commerceLimits                                            OpenAIModelLimits
	maxInput                                                  int64
	sharedMode                                                bool
	vision                                                    bool
}

type book struct {
	openAIModalities map[string]openAIModalities
	openAICardHashes map[string][sha256.Size]byte
	bailianVision    map[string]bool
	images           imageDirectory
	fetching         sync.Mutex
	mediaSheet       []byte // Immutable public document. Writers hold fetching and mu.
	mediaAt          time.Time
	mu               sync.RWMutex
	rows             map[string]Observation
	// The validated text model facts share the same sheet/card owner, but
	// not the one-minute manual test offer lifecycle.
	commerceRows  map[string]Observation
	cacheGuideSHA string
	cacheGuideAt  time.Time
	guideFetching sync.Mutex
	digest        [sha256.Size]byte
	publicDetail  [sha256.Size]byte
	public        map[string]Observation
	hints         map[string]DirectoryHint
	freshUntil    time.Time
	candidates    []string

	// In-flight requests/backoff for automatic public-document refreshes.
	commerceRefresh map[string]commerceDocumentRefresh
}
type Catalog struct {
	// Only non-nil on a private, single-call public capability reader.
	documents map[string][]byte
	client    *http.Client
	books     map[string]*book
	now       func() time.Time
}

func New(transport http.RoundTripper) *Catalog {
	c := &Catalog{
		client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		books:  map[string]*book{"openai": {}, "bailian": {}}, now: time.Now,
	}
	for _, provider := range presetVendors {
		c.books[provider] = &book{}
	}
	return c
}

// Current is local even on cache miss. Submission, ledger transaction guards
// and the final provider handoff must never start a fresh price lookup.
func (c *Catalog) Current(provider, model string, at time.Time) (Observation, bool) {
	return c.CurrentAbility(provider, model, "", at)
}

// Non-text observations must not be usable by existing automatic text
// publication or test paths. Model IDs cannot contain the key separator.
func rateKey(model, ability string) string {
	if ability == "" || ability == "text" {
		return model
	}
	return ability + "\x00" + model
}

func (c *Catalog) CurrentAbility(provider, model, ability string, at time.Time) (Observation, bool) {
	b := c.books[provider]
	if b == nil || strings.ContainsRune(model, '\x00') || strings.ContainsRune(ability, '\x00') {
		return Observation{}, false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	r, ok := b.rows[rateKey(model, ability)]
	return r, ok && at.Before(r.Until)
}

func (c *Catalog) fetch(ctx context.Context, url string, limit int64, allow func(context.Context) bool) ([]byte, string) {
	if !allow(ctx) {
		return nil, "account-changed"
	}
	if data := c.documents[url]; len(data) > 0 && int64(len(data)) <= limit {
		return data, ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "price-unavailable"
	}
	req.Header.Set("Accept", documentType(url))
	req.Header.Set("Cache-Control", "no-cache")
	res, err := c.client.Do(req)
	if err != nil {
		return nil, "price-unavailable"
	}
	defer res.Body.Close()
	media, params, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || res.StatusCode != http.StatusOK || len(res.Header.Values("Content-Type")) != 1 || media != documentType(url) || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") || res.ContentLength > limit {
		return nil, "price-unavailable"
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit || !utf8.Valid(data) {
		return nil, "price-unavailable"
	}
	if c.documents != nil {
		c.documents[url] = data
	}
	return data, ""
}

func (b *book) invalidateOpenAI(model string, digest [sha256.Size]byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.openAICardHashes == nil {
		b.openAICardHashes = make(map[string][sha256.Size]byte)
	}
	b.openAICardHashes[model] = digest
	if b.openAIModalities[model].detail != digest {
		delete(b.openAIModalities, model)
	}
	for k, old := range b.rows {
		if old.PublicModel == model && old.Detail != digest {
			delete(b.rows, k)
		}
	}
	for k, old := range b.commerceRows {
		if old.PublicModel == model && old.Detail != digest {
			delete(b.commerceRows, k)
		}
	}
}

// No network read: a newer observed official document invalidates older
// durable supplier facts. A fresh process may use their bounded lifetime;
// lack of an observation is not evidence of a price change.
func (c *Catalog) CommerceDocumentsCurrent(model string, price, card [sha256.Size]byte) bool {
	if c == nil || c.books["openai"] == nil || price == ([sha256.Size]byte{}) || card == ([sha256.Size]byte{}) {
		return false
	}
	b := c.books["openai"]
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.digest != ([sha256.Size]byte{}) && b.digest != price {
		return false
	}
	if current, known := b.openAICardHashes[model]; known && current != card {
		return false
	}
	return true
}

// CommerceExecutionDocumentsCurrent is stricter than the configuration-only
// negative invalidation check. A cold process has no execution authority.
// Match the exact model and fixed snapshot to a successfully verified current
// public observation; this check (including execution and handoff) never fetches.
// Empty/true denotes only a verified legacy three-rate contract. A declared write tariff
// without matching explicit-mode evidence must not fall back to v2. No fetch at handoff.
func (c *Catalog) CommerceExecutionDocumentsCurrent(model string, capacity ai.CommerceModelCapacity, maxInput, input, output, cached int64, at time.Time) (string, bool) {
	if c == nil || c.books["openai"] == nil || !capacity.CurrentAt(at) {
		return "", false
	}
	b := c.books["openai"]
	b.mu.RLock()
	defer b.mu.RUnlock()
	r, ok := b.commerceRows[model]
	if !ok || !commerceObservationCurrent(r, at) || b.digest != r.Document || b.openAICardHashes[r.PublicModel] != r.Detail {
		return "", false
	}
	matches := r.Model == model && r.PublicModel == capacity.PublicModel && r.ConfirmedSnapshot == capacity.Snapshot &&
		hex.EncodeToString(r.Document[:]) == capacity.PriceDocumentSHA && hex.EncodeToString(r.Detail[:]) == capacity.ModelCardSHA &&
		r.CommerceLimits == (OpenAIModelLimits{capacity.ContextTokens, capacity.InputTokens, capacity.OutputTokens}) &&
		r.EnterpriseMaxInput == maxInput && r.Input == input && r.Output == output && r.Cached == cached
	if !matches || !r.cacheWriteRequired {
		return "", matches
	}
	if !r.explicitCacheEligible || b.cacheGuideSHA == "" || at.Before(b.cacheGuideAt) || !at.Before(b.cacheGuideAt.Add(ai.CommerceModelCapacityLifetime)) {
		return "", false
	}
	return b.cacheGuideSHA, true
}

func commerceObservationCurrent(r Observation, at time.Time) bool {
	observed := r.Until.Add(-time.Minute)
	return r.ConfirmedSnapshot != "" && r.CommerceLimits != (OpenAIModelLimits{}) &&
		!at.Before(observed) && at.Before(observed.Add(ai.CommerceModelCapacityLifetime)) &&
		(r.ValidBefore.IsZero() || at.Before(r.ValidBefore))
}

// Resolve is only for the explicitly requested offer, never page loads.
// Serialize refreshes per public source; a changed price document invalidates
// every previous row (including aliases) before any more offers are issued.
func (c *Catalog) Resolve(ctx context.Context, provider, model string, allow func(context.Context) bool) (Observation, string) {
	return c.ResolveAbility(ctx, provider, model, "", allow)
}

func (c *Catalog) ResolveAbility(ctx context.Context, provider, model, ability string, allow func(context.Context) bool) (Observation, string) {
	r, reason := c.resolveAbility(ctx, provider, model, ability, allow)
	if reason == priceFetchBusy {
		reason = "price-unavailable"
	}
	return r, reason
}

const priceFetchBusy = "price-fetch-busy"

func (c *Catalog) resolveAbility(ctx context.Context, provider, model, ability string, allow func(context.Context) bool) (Observation, string) {
	var r Observation
	b := c.books[provider]
	image := ability == "generation" || ability == "editing"
	vision := ability == "vision"
	if b == nil || (image || vision) && provider != "openai" && provider != "bailian" && !(image && ai.PresetImageProvider(provider)) ||
		!image && !vision && ability != "" && ability != "text" {
		return r, "unsupported-protocol"
	}
	if allow == nil || !allow(ctx) {
		return r, "account-changed"
	}
	if old, ok := c.CurrentAbility(provider, model, ability, c.now()); ok && old.Until.Sub(c.now()) >= 20*time.Second {
		return old, ""
	}
	if !b.fetching.TryLock() {
		return r, priceFetchBusy
	}
	defer b.fetching.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if provider != "openai" && provider != "bailian" {
		if image {
			return c.resolveImage(ctx, b, provider, model, ability, allow)
		}
		return c.resolvePreset(ctx, b, provider, model, allow)
	}
	limit := int64(256 << 10)
	r.Source = openAIURL
	if provider == "bailian" {
		r.Source = bailianURL
		limit = 2 << 20
	}
	start := c.now().UTC()
	doc := b.mediaSheet
	// A model detail can request multiple capabilities. Share only the
	// anonymous source, never a quote, without extending its original expiry.
	if (image || vision) && len(doc) > 0 && !start.Before(b.mediaAt) && start.Sub(b.mediaAt) < 40*time.Second {
		start = b.mediaAt
	} else {
		var why string
		doc, why = c.fetch(ctx, r.Source, limit, allow)
		if why != "" {
			return r, why
		}
	}
	r.Document = sha256.Sum256(doc)
	b.keepSheet(doc, start, r.Document)
	var ok bool
	scope := priceScope{vision: vision}
	if provider == "openai" && image {
		name, tokens := imagePriceRow(openAIImageCandidates(doc), model)
		if name == "" {
			return r, "unsupported-protocol"
		}
		r.ImageCandidate = true
		r.Provider, r.Model, r.PublicModel = provider, model, name
		if name == model {
			r.ImageTokens = tokens
		}
		detail, why := c.fetch(ctx, "https://developers.openai.com/api/docs/models/"+name+".md", 256<<10, allow)
		if why != "" {
			return r, why
		}
		r.Detail = sha256.Sum256(detail)
		b.invalidateOpenAI(name, r.Detail)
		md := parseOpenAI(detail)
		snapshot, supported := md.imageSnapshot(name, ability, tokens)
		if !supported || model != name && model != snapshot {
			return r, "unsupported-protocol"
		}
		r.Snapshot, r.ImageTokens, ok = snapshot, tokens, true
		// A verified default snapshot also classifies the exact dated ID.
		// The other endpoint must be explicitly present on this same page.
		scope.modalities.snapshot = snapshot
		scope.modalities.abilities.Generation = md.endpoint("Image generation", "`v1/images/generations`")
		scope.modalities.abilities.Editing = md.endpoint("Image edit", "`v1/images/edits`")
	} else if provider == "openai" {
		row, found := scope.openAIPrice(doc, model)
		if !found || !openAISlug.MatchString(row.Model) {
			return r, "price-missing"
		}
		r.PublicModel = row.Model
		// Only the vendor's public slug may enter this URL.
		detail, why := c.fetch(ctx, "https://developers.openai.com/api/docs/models/"+row.Model+".md", 256<<10, allow)
		if why != "" {
			return r, why
		}
		r.Detail = sha256.Sum256(detail)
		b.invalidateOpenAI(row.Model, r.Detail)
		r.Price, ok = scope.verifyOpenAI(row, detail, model)
		r.ConfirmedSnapshot = scope.confirmedSnapshot
		r.CommerceLimits = scope.commerceLimits
		r.cacheWriteRequired, r.explicitCacheEligible = scope.cacheWriteRequired, scope.explicitCacheEligible
	} else if image {
		if amount := bailianImages(doc)[model]; amount > 0 {
			r.Price = Price{Provider: provider, Model: model}
			r.PublicModel, r.ImageMicros, ok = model, amount, true
		}
	} else if vision {
		r.Price, ok = scope.bailianRow(bailianVisionSheet(doc), model)
		if !ok {
			r.Price, ok = scope.bailianPrice(doc, model)
			if ok {
				detail, why := c.fetch(ctx, bailianVisionURL, 256<<10, allow)
				if why != "" {
					return r, why
				}
				r.Detail = sha256.Sum256(detail)
				supported := bailianVisionModels(detail)
				b.observeBailianVision(r.Detail, supported)
				ok = supported[model]
			}
		}
	} else {
		r.Price, ok = scope.bailianPrice(doc, model)
	}
	if !ok || r.Provider != provider || r.Model != model || !image && (r.Input <= 0 || r.Output <= 0 || r.Cached < 0 || r.Cached > r.Input) || vision && scope.maxInput < 4096 {
		return r, "price-missing"
	}
	if ctx.Err() != nil {
		return r, "price-unavailable"
	}
	if !allow(ctx) {
		return r, "account-changed"
	}
	r.Until = start.Add(time.Minute)
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, old := range b.rows {
		if !c.now().Before(old.Until) {
			delete(b.rows, k)
		}
	}
	if len(b.rows) >= 1024 {
		return r, "price-unavailable"
	}
	r.EnterpriseMaxInput, r.EnterpriseSharedMode = scope.maxInput, scope.sharedMode
	if scope.modalities.snapshot != "" {
		if b.openAIModalities == nil {
			b.openAIModalities = make(map[string]openAIModalities)
		}
		scope.modalities.detail = r.Detail
		b.openAIModalities[r.PublicModel] = scope.modalities
	}
	b.rows[rateKey(model, ability)] = r
	if provider == "openai" && !image && !vision && commerceObservationCurrent(r, c.now()) {
		if b.commerceRows == nil {
			b.commerceRows = make(map[string]Observation)
		}
		for k, old := range b.commerceRows {
			if !commerceObservationCurrent(old, c.now()) {
				delete(b.commerceRows, k)
			}
		}
		if len(b.commerceRows) < 1024 {
			b.commerceRows[model] = r
		}
	}
	return r, ""
}
