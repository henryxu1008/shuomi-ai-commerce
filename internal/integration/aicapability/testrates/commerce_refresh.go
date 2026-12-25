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

// Only the saved model ID is supplied by the purpose owner. Resolve remains the
// single authority for bounded GETs to the fixed official pricing sheet and card;
// it checks allow before each read and before returning the observation.
func (c *Catalog) RefreshCommerceDocuments(ctx context.Context, model string, allow func(context.Context) bool) {
	if c == nil || ctx == nil || ctx.Err() != nil || !ai.ValidRegisteredPlatformTextModel(model) || allow == nil || !allow(ctx) {
		return
	}
	b := c.books["openai"]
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
	_, reason := c.Resolve(ctx, "openai", model, allow)
	b.mu.Lock()
	// Revocation/caller cancellation says nothing about the public source and
	// must not cause a different authorized tenant to back off.
	if reason == "account-changed" || ctx.Err() == context.Canceled {
		delete(b.commerceRefresh, model)
	} else {
		b.commerceRefresh[model] = commerceDocumentRefresh{until: c.now().Add(30 * time.Second)}
	}
	close(done)
	b.mu.Unlock()
}
