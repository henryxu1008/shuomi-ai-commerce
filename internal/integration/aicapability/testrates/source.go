package testrates

import (
	"context"
	"crypto/sha256"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	SourceVersion = "official-public-v1"
	openAIURL     = "https://developers.openai.com/api/docs/pricing.md"
	bailianURL    = "https://help.aliyun.com/zh/model-studio/model-pricing.md"
)

// An observation records the verified short test rate and any narrower
// applicability for enterprise publication. Zero max input means test only.
// The price limit is not a model capacity or permission to send.
type Observation struct {
	Price
	EnterpriseMaxInput   int64
	EnterpriseSharedMode bool
	Source, PublicModel  string
	Document, Detail     [sha256.Size]byte
	Until                time.Time
	ValidBefore          time.Time // input tariff or schedule boundary when earlier than the default publication lifetime
}

const untieredInputLimit int64 = 1_000_000_000

// Keep a tentative parser result private until the entire observation
// (including the model page and the final authorization check) is valid.
type priceScope struct {
	maxInput   int64
	sharedMode bool
}

type book struct {
	fetching   sync.Mutex
	mu         sync.RWMutex
	rows       map[string]Observation
	digest     [sha256.Size]byte
	public     map[string]Observation
	freshUntil time.Time
	candidates []string
}
type Catalog struct {
	client *http.Client
	books  map[string]*book
	now    func() time.Time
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
	b := c.books[provider]
	if b == nil {
		return Observation{}, false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	r, ok := b.rows[model]
	return r, ok && at.Before(r.Until)
}

func (c *Catalog) fetch(ctx context.Context, url string, limit int64, allow func(context.Context) bool) ([]byte, string) {
	if !allow(ctx) {
		return nil, "account-changed"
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
	return data, ""
}

// Resolve is only for the explicitly requested offer, never page loads.
// Serialize refreshes per public source; a changed price document invalidates
// every previous row (including aliases) before any more offers are issued.
func (c *Catalog) Resolve(ctx context.Context, provider, model string, allow func(context.Context) bool) (Observation, string) {
	var r Observation
	b := c.books[provider]
	if b == nil {
		return r, "unsupported-protocol"
	}
	if !allow(ctx) {
		return r, "account-changed"
	}
	if old, ok := c.Current(provider, model, c.now()); ok && old.Until.Sub(c.now()) >= 20*time.Second {
		return old, ""
	}
	if !b.fetching.TryLock() {
		return r, "price-unavailable"
	}
	defer b.fetching.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if provider != "openai" && provider != "bailian" {
		return c.resolvePreset(ctx, b, provider, model, allow)
	}
	limit := int64(256 << 10)
	r.Source = openAIURL
	if provider == "bailian" {
		r.Source = bailianURL
		limit = 2 << 20
	}
	start := c.now().UTC()
	doc, why := c.fetch(ctx, r.Source, limit, allow)
	if why != "" {
		return r, why
	}
	r.Document = sha256.Sum256(doc)
	b.reset(r.Document)
	var ok bool
	var scope priceScope
	if provider == "openai" {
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
		b.mu.Lock()
		for k, old := range b.rows {
			if old.PublicModel == row.Model && old.Detail != r.Detail {
				delete(b.rows, k)
			}
		}
		b.mu.Unlock()
		r.Price, ok = scope.verifyOpenAI(row, detail, model)
	} else {
		r.Price, ok = scope.bailianPrice(doc, model)
	}
	if !ok || r.Provider != provider || r.Model != model || r.Input <= 0 || r.Output <= 0 || r.Cached < 0 || r.Cached > r.Input {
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
	b.rows[model] = r
	return r, ""
}
