package routeconfiguration

import (
	"context"
	"maps"
	"slices"
	"time"

	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

// Enumerate registrations, not user-visible directories or invocations. Read
// only account metadata and the existing model drafts/publications.
func (s *PlatformChannels) publicTargets(ctx context.Context) map[string]map[string]textTestTarget {
	targets := map[string]map[string]textTestTarget{}
	if s == nil || s.Management == nil || s.Catalog == nil || s.Catalog.Managed == nil || s.Reader == nil || s.TextTests == nil || !s.TextTests.cfg.UnifiedText {
		return targets
	}
	add := func(t textTestTarget) {
		p := t.meta.Provider
		if targets[p] == nil {
			targets[p] = map[string]textTestTarget{}
		}
		targets[p][t.model] = t
	}
	rows, err := s.Management.RegisteredConnections(ctx, cred.PlatformOwner)
	if err == nil {
		for _, row := range rows {
			if row.Registration == nil || !s.TextTests.cfg.unifiedAccount(platformAccountMetadata(row), time.Now()) {
				continue
			}
			v := PlatformChannelView{Connection: row, RegisteredText: s.registeredTextView(ctx, row), BailianChatDrafts: s.bailianDraftView(ctx, row)}
			v.ModelDraft, _ = s.modelDraftView(ctx, row)
			for _, model := range platformCategoryModels(v) {
				t, e := s.textTestTarget(ctx, row.ConnectionID, model.target.model)
				if e == nil && t.meta == model.target.meta && t.registration == model.target.registration && s.TextTests.eligible(t, time.Now()) == "" {
					add(t)
				}
			}
		}
	}
	if org := s.OwnedTextOrganization(); org != "" {
		rows, e := s.Management.RegisteredConnections(ctx, org)
		if e == nil {
			for _, row := range rows {
				a, e := s.readOwnedAccount(ctx, org, row.ConnectionID)
				if e != nil {
					continue
				}
				for _, item := range a.drafts.Models {
					if item.CredentialRevision == a.meta.Revision {
						add(a.target(item))
					}
				}
			}
		}
	}
	return targets
}

func (s *PlatformChannels) publicTargetCurrent(ctx context.Context, t textTestTarget) bool {
	m := t.meta
	if ctx.Err() != nil || m.OrganizationID == "" {
		return false
	}
	if m.OrganizationID == cred.PlatformOwner {
		now, err := s.textTestTarget(ctx, m.ConnectionID, t.model)
		return err == nil && now == t && s.TextTests.cfg.unifiedAccount(m, time.Now()) && s.TextTests.eligible(t, time.Now()) == ""
	}
	now, err := s.ownedTextTarget(ctx, m.OrganizationID, m.ConnectionID, t.model)
	return err == nil && now == t
}

type capabilityKey struct{ provider, model string }
type capabilityChecks map[capabilityKey]time.Time

func (s *PlatformChannels) refreshCapabilities(ctx context.Context, next capabilityChecks) error {
	targets := s.publicTargets(ctx)
	for k := range next {
		if _, ok := targets[k.provider][k.model]; !ok {
			delete(next, k)
		}
	}
	var last error
	for _, provider := range slices.Sorted(maps.Keys(targets)) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		models := targets[provider]
		index, err := d.ReadPublicCapabilities(ctx, s.Reader, provider)
		if err != nil {
			last = err
			continue
		}
		now := time.Now()
		var ids []string
		for id := range models {
			if !now.Before(next[capabilityKey{provider, id}]) {
				ids = append(ids, id)
			}
		}
		// Prefer new registrations, then the oldest attempts. Failed or absent
		// documents cannot monopolize a provider's budget.
		slices.SortFunc(ids, func(a, b string) int {
			return next[capabilityKey{provider, a}].Compare(next[capabilityKey{provider, b}])
		})
		ids = ids[:min(len(ids), testrates.PublicAbilityBatch)]
		if len(ids) == 0 {
			continue
		}
		allow := func(ctx context.Context, id string) bool { return s.publicTargetCurrent(ctx, models[id]) }
		batch, cancel := context.WithTimeout(ctx, 90*time.Second)
		facts, complete := s.TextTests.rates.ReadPublicAbilities(batch, provider, ids, allow)
		cancel()
		changes := map[string]d.PublicAbilities{}
		for _, id := range ids {
			next[capabilityKey{provider, id}] = now.Add(15 * time.Minute)
			if h, ok := facts[id]; ok && allow(ctx, id) {
				if !complete {
					h = h.Merge(DirectoryHint(index.Models[id]))
				}
				changes[id] = d.PublicAbilities(h)
			}
		}
		if err := index.Update(ctx, s.Writer, changes); err != nil {
			last = err
			continue
		}
		// Classification is deliberately isolated from executable terms.
		// Only a current registration can warm the latter, via the same
		// anonymous verifier as send preparation. No keys or test receipts.
		docs, stop := context.WithTimeout(ctx, 90*time.Second)
		for _, id := range ids {
			h, changed := changes[id]
			t := models[id]
			// An explicitly withdrawn endpoint may no longer appear among
			// classified results. Let the official document parser see it.
			eligible := func() bool {
				if t.meta.OrganizationID == cred.PlatformOwner {
					// The platform registration also holds image-only models.
					// Warm current or formerly classified text targets only.
					return (h.Text || index.Models[id].Text) && s.TextTests.platformCommerceEnabled(t, time.Now()) && s.TextTests.ownedCommerceProject == s.ProjectID
				}
				return s.OwnedCommerceActionEnabled(t.meta.OrganizationID) &&
					(t.enterpriseOpenAI || (h.Text || index.Models[id].Text) && provider == boundedCommerceProvider(t.meta.Channel))
			}
			if (!changed || h.Text) && eligible() {
				current := func(ctx context.Context) bool {
					return eligible() && allow(ctx, id)
				}
				s.TextTests.rates.RefreshProviderCommerceDocuments(docs, provider, id, current)
				if _, ok := s.TextTests.rates.ProviderCommerceObservation(provider, id, time.Now()); !ok {
					continue // retry missing terms on the shorter interval
				}
			}
			if changed {
				next[capabilityKey{provider, id}] = now.Add(6 * time.Hour)
			}
		}
		stop()
	}
	return last
}

// A standalone commerce owner has no general directory grant. Only follow
// an already verified registration seen on its authorized management page.
// No request, credentials or business data pass to the background worker.
type commerceHint struct{ org, connection, model, proof string }

func (s *PlatformChannels) refreshCommerceHint(ctx context.Context, h commerceHint) {
	current := func(check context.Context) bool {
		if h.proof == "" || check.Err() != nil {
			return false
		}
		a, err := s.readCommerceActionAccount(check, h.org, h.connection)
		if err != nil {
			return false
		}
		for _, m := range a.drafts.Models {
			if m.Model == h.model && m.CredentialRevision == a.meta.Revision {
				q, err := s.commerceActionConfiguration(check, a, m)
				return err == nil && q.BoundEvidenceVersion == h.proof
			}
		}
		return false
	}
	s.TextTests.rates.RefreshCommerceDocuments(ctx, h.model, current)
}

// Only installed by the normal application, never by the isolated recovery
// worker. Startup does not wait on public network access.
func (s *PlatformChannels) MaintainPublicCapabilities(ctx context.Context, warn func()) {
	if s.TextTests == nil || s.TextTests.rates == nil {
		return
	}
	unified := s.Writer != nil && s.TextTests.cfg.UnifiedText
	if !unified && s.TextTests.commerceHints == nil {
		return
	}
	next := capabilityChecks{}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case h := <-s.TextTests.commerceHints:
			s.refreshCommerceHint(ctx, h)
		case <-timer.C:
			if unified {
				if err := s.refreshCapabilities(ctx, next); err != nil && ctx.Err() == nil {
					warn()
				}
				timer.Reset(2 * time.Minute)
			}
		}
	}
}
