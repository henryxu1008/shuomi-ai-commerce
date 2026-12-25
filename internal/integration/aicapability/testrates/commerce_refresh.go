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
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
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
	_, reason := c.resolveAbility(ctx, "openai", model, "", allow)
	// Different models share the existing supplier fetch slot. Local
	// contention is not an upstream failure and must not impose cooldown.
	for reason == priceFetchBusy && ctx.Err() == nil {
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-timer.C:
			_, reason = c.resolveAbility(ctx, "openai", model, "", allow)
		case <-ctx.Done():
			timer.Stop()
		}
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
