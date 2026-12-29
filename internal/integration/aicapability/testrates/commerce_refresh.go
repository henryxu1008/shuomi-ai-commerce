package testrates

import (
	"context"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

type commerceDocumentRefresh struct {
	done  chan struct{}
	until time.Time
}

// Only the saved model ID is supplied by the purpose owner. Resolve verifies
// the fixed pricing sheet and model card; when the observed tariff requires it,
// verify the fixed public cache guide under the same budget and authorization.
func (c *Catalog) RefreshCommerceDocuments(ctx context.Context, model string, allow func(context.Context) bool) {
	c.RefreshProviderCommerceDocuments(ctx, "openai", model, allow)
}

func (c *Catalog) RefreshProviderCommerceDocuments(ctx context.Context, provider, model string, allow func(context.Context) bool) {
	if c == nil || ctx == nil || ctx.Err() != nil || !ai.ValidRegisteredPlatformTextModel(model) || allow == nil || !allow(ctx) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	b := c.books[provider]
	if b == nil {
		return
	}
	b.mu.Lock()
	now := c.now()
	if f, ok := b.commerceRefresh[model]; ok && (f.done != nil || now.Before(f.until)) {
		b.mu.Unlock()
		if f.done != nil {
			select {
			case <-f.done:
			case <-ctx.Done():
			}
		}
		return
	}
	for k, f := range b.commerceRefresh {
		if f.done == nil && !now.Before(f.until) {
			delete(b.commerceRefresh, k)
		}
	}
	if len(b.commerceRefresh) >= 1024 {
		b.mu.Unlock()
		return
	}
	if b.commerceRefresh == nil {
		b.commerceRefresh = make(map[string]commerceDocumentRefresh)
	}
	done := make(chan struct{})
	b.commerceRefresh[model] = commerceDocumentRefresh{done: done}
	b.mu.Unlock()
	observation, reason := c.resolveAvailable(ctx, provider, model, "", allow)
	if reason == "" && provider == "openai" && observation.explicitCacheEligible {
		c.refreshCacheGuide(ctx, b, allow)
	}
	b.mu.Lock()
	// Revocation/caller cancellation says nothing about the public source and
	// must not cause a different authorized tenant to back off.
	if reason == "account-changed" || reason == priceFetchBusy || ctx.Err() == context.Canceled {
		delete(b.commerceRefresh, model)
	} else {
		b.commerceRefresh[model] = commerceDocumentRefresh{until: c.now().Add(30 * time.Second)}
	}
	close(done)
	b.mu.Unlock()
}

// CurrentTextReference reads only the registered model's current public text
// terms. The short offer window may have closed while the verified business
// documents remain current. Neither window is extended by a display read.
// Quotes, publication and execution keep their own checks.
func (c *Catalog) CurrentTextReference(provider, model string, at time.Time) (Observation, bool) {
	if !c.SupportsAbility(provider, "") {
		return Observation{}, false
	}
	r, ok := c.Current(provider, model, at)
	if !ok {
		r, ok = c.ProviderCommerceObservation(provider, model, at)
	}
	if !ok || r.Provider != provider || r.Model != model || r.ImageCandidate || r.visionOnly ||
		r.ImageMicros != 0 || r.Input <= 0 || r.Output <= 0 || r.Cached < 0 || r.Cached > r.Input ||
		!r.ValidBefore.IsZero() && !at.Before(r.ValidBefore) {
		return Observation{}, false
	}
	return r, true
}
