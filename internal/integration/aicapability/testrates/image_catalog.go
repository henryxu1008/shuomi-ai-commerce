package testrates

import (
	"context"
	"crypto/sha256"
	"slices"
	"strings"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

const routerImageURL = "https://openrouter.ai/api/v1/images/models"
const siliconImageDoc = "https://docs.siliconflow.cn/docs/api/images-generations-post"

// Called under fetching after reading an official document and before
// parsing it. A change invalidates *all* dependent snapshots, even when the
// new document is unusable. Unrelated text and image URLs are independent.
func (b *book) observeSchedule(provider, source string, digest [32]byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rows == nil {
		b.rows = make(map[string]Observation)
	}
	text, ids := source == providerpreset.OfficialTextPriceURL(provider), source == publicIDSource(provider)
	if text && b.digest != digest || ids && b.publicDetail != digest {
		b.public, b.hints, b.candidates, b.freshUntil = nil, nil, nil, time.Time{}
		b.commerceRows = nil
	}
	if text {
		b.digest = digest
	}
	if ids {
		b.publicDetail = digest
	}
	image := source == imageSource(provider)
	extra := source == imageDetailSource(provider)
	if image && b.images.doc != digest || extra && b.images.detail != digest {
		b.images = imageDirectory{}
	}
	for key, r := range b.rows {
		primary, detail := text, ids
		if r.Preset.Provider != "" {
			primary, detail = image, extra
		}
		if primary && r.Document != digest || detail && r.Detail != digest {
			delete(b.rows, key)
		}
	}
}
func imageSource(provider string) string {
	if provider == "openrouter" {
		return routerImageURL
	}
	return providerpreset.OfficialTextPriceURL(provider)
}
func imageDetailSource(provider string) string {
	switch provider {
	case "volcengine":
		return publicIDSource(provider)
	case "siliconflow":
		return siliconImageDoc
	}
	return ""
}

type imageDirectory struct {
	until       time.Time
	source      string
	doc, detail [32]byte
	ids         []string
	hints       map[string]DirectoryHint
	rows        map[string]ai.PresetImage
}

func (d *imageDirectory) add(provider string, rows []ai.PresetImage) {
	for _, p := range rows {
		if p.Provider != provider || !p.Valid() {
			continue
		}
		key := rateKey(p.Model, p.Ability)
		if _, exists := d.rows[key]; exists {
			d.rows[key] = ai.PresetImage{}
			continue
		}
		d.rows[key] = p
		if !slices.Contains(d.ids, p.Model) {
			d.ids = append(d.ids, p.Model)
		}
	}
}

// Public, credential-free evidence. Endpoint details are read only for an
// explicitly selected public ID, never by expanding the model list into N calls.
func (c *Catalog) loadImages(ctx context.Context, b *book, provider string, allow func(context.Context) bool) (imageDirectory, string) {
	now := c.now().UTC()
	if b.images.until.Sub(now) >= 20*time.Second {
		return b.images, ""
	}
	source := imageSource(provider)
	doc, why := c.fetch(ctx, source, 5<<20, allow)
	if why != "" {
		return imageDirectory{}, why
	}
	d := imageDirectory{source: source, until: now.Add(time.Minute), doc: sha256.Sum256(doc), rows: map[string]ai.PresetImage{}}
	var aux []byte
	b.observeSchedule(provider, source, d.doc)
	location := imageDetailSource(provider)
	if location != "" {
		aux, why = c.fetch(ctx, location, 2<<20, allow)
		if why != "" {
			return imageDirectory{}, why
		}
		d.detail = sha256.Sum256(aux)
		b.observeSchedule(provider, location, d.detail)
	}
	switch provider {
	case "openrouter":
		d.ids = routerImageIDs(doc)
		d.hints = routerImageHints(doc)
	case "google":
		d.add(provider, googleImages(doc))
	case "grsai":
		d.add(provider, grsaiImages(doc))
	default:
		d.add(provider, domesticImages(provider, doc, aux))
	}
	if ctx.Err() != nil || !allow(ctx) {
		return imageDirectory{}, "account-changed"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, r := range b.rows {
		if !now.Before(r.Until) || r.Preset.Provider != "" && (r.Document != d.doc || provider != "openrouter" && r.Detail != d.detail) {
			delete(b.rows, k)
		}
	}
	if len(d.ids) > 2048 || len(d.ids) == 0 {
		return imageDirectory{}, "price-missing"
	}
	b.images = d
	return d, ""
}

type ImageListing struct {
	Model               string
	Hint                DirectoryHint
	Generation, Editing ai.PresetImage
}

func (c *Catalog) ImageListings(ctx context.Context, provider string, allow func(context.Context) bool) []ImageListing {
	b := c.books[provider]
	if !ai.PresetImageProvider(provider) || b == nil || allow == nil || !allow(ctx) || !b.fetching.TryLock() {
		return nil
	}
	defer b.fetching.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	d, why := c.loadImages(ctx, b, provider, allow)
	if why != "" {
		return nil
	}
	var out []ImageListing
	for _, m := range d.ids {
		if ai.ValidRegisteredPlatformTextModel(m) {
			out = append(out, ImageListing{m, d.hints[m], d.rows[rateKey(m, "generation")], d.rows[rateKey(m, "editing")]})
		}
	}
	return out
}
func (d imageDirectory) permits(provider, model, kind string) bool {
	if provider != "openrouter" {
		return true
	}
	h := d.hints[model]
	return kind == "editing" && h.Editing || kind == "generation" && h.Generation
}

func (c *Catalog) resolveImage(ctx context.Context, b *book, provider, model, kind string, allow func(context.Context) bool) (Observation, string) {
	var empty Observation
	d, why := c.loadImages(ctx, b, provider, allow)
	if why != "" {
		return empty, why
	}
	if !slices.Contains(d.ids, model) {
		return empty, "unsupported-protocol"
	}
	if provider == "openrouter" {
		if !d.permits(provider, model, kind) {
			return empty, "unsupported-protocol"
		}
		if !routerSlug.MatchString(model) || len(model) > 128 {
			return empty, "unsupported-protocol"
		}
		data, reason := c.fetch(ctx, routerImageURL+"/"+model+"/endpoints", 2<<20, allow)
		if reason != "" {
			return empty, reason
		}
		d.detail = sha256.Sum256(data)
		d.rows = map[string]ai.PresetImage{}
		d.add(provider, routerImages(model, data))
	}
	now := c.now().UTC()
	if ctx.Err() != nil || !allow(ctx) || !now.Before(d.until) {
		return empty, "account-changed"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rows == nil {
		b.rows = map[string]Observation{}
	}
	for key, old := range b.rows {
		if old.Preset.Provider != "" && old.Model == model && old.Detail != d.detail || !now.Before(old.Until) {
			delete(b.rows, key)
		}
	}
	if len(b.rows) > 1022 {
		return empty, "price-unavailable"
	}
	for _, a := range []string{"generation", "editing"} {
		key := rateKey(model, a)
		p := d.rows[key]
		if !d.permits(provider, model, a) || !p.Matches(provider, model, a) {
			delete(b.rows, key)
			continue
		}
		b.rows[key] = Observation{Price: Price{Provider: provider, Model: model}, PublicModel: model, Preset: p, Source: d.source, Document: d.doc, Detail: d.detail, Until: d.until}
	}
	r, ok := b.rows[rateKey(model, kind)]
	if !ok {
		if strings.EqualFold(provider, "openrouter") {
			return Observation{ImageCandidate: true}, "price-missing"
		}
		return empty, "unsupported-protocol"
	}
	return r, ""
}
