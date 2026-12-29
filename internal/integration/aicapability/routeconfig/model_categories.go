package routeconfiguration

import (
	"context"
	"slices"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// ModelAbilities is a list filter only. It carries no quote, readiness,
// test receipt or organization scope and cannot authorize any action.
type ModelAbilities struct {
	Model     string   `json:"model"`
	Abilities []string `json:"abilities"`
}

type categoryModel struct {
	target textTestTarget
	text   bool
}

func platformCategoryModels(v PlatformChannelView) []categoryModel {
	c := v.Connection
	if c.OrganizationID != cred.PlatformOwner || c.Registration == nil {
		return nil
	}
	m := platformAccountMetadata(c)
	_, preset := providerpreset.PlatformTextProfile(c.Registration.Template)
	// Both the draft and the historical "text models" collection may hold
	// image-only IDs. Only an actual text price link or text receipt is evidence.
	models := []categoryModel{}
	positions := map[string]int{}
	verifiedText := func(id string) bool {
		return slices.Contains(v.VerifiedTextModels, id) || slices.Contains(v.VerifiedOpenAITextProbes, id) ||
			slices.ContainsFunc(v.VerifiedPurposes, func(e VerifiedPlatformPurpose) bool {
				return e.Model == id && len(e.Purposes) > 0
			})
	}
	add := func(id, version, source string, text bool) {
		if i, found := positions[id]; found {
			models[i].text = models[i].text || text
			return
		}
		positions[id] = len(models)
		t := textTestTarget{meta: m, registration: c.Registration.Revision, source: source, model: id, version: version, registeredScope: source == "registered-text", preset: preset && source == "registered-text" && c.Registration.Template == m.Channel}
		models = append(models, categoryModel{target: t, text: text || verifiedText(id)})
	}
	if drafts := v.BailianChatDrafts; drafts != nil {
		for _, item := range drafts.Models {
			add(item.Model, item.Version, c.Registration.Template, false)
		}
	}
	if registered := v.RegisteredText; registered != nil {
		for _, item := range registered.Models {
			add(item.Model, item.Version, "registered-text", item.PriceID != "")
		}
	}
	if p := v.Publication; p != nil {
		for _, item := range p.TextModels {
			add(item.Model, item.Version, c.Registration.Template, item.PriceID != "")
		}
	}
	if c.Registration.Template == cred.OfficialMiniTemplate || c.Registration.Template == cred.CompatibleMiniTemplate {
		// The fixed model has its own publication, outside TextModels.
		// The template identifies the ID, never its capabilities.
		add(miniModel, v.Revision, c.Registration.Template, v.Publication != nil && v.Publication.PriceID != "")
	}
	if draft := v.ModelDraft; draft != nil && draft.Saved != nil {
		add(draft.Saved.Model, draft.Saved.Version, "model-draft", false)
	}
	return models
}
func (s *PlatformChannels) platformModelAbilities(ctx context.Context, v PlatformChannelView) []ModelAbilities {
	models := platformCategoryModels(v)
	if len(models) == 0 {
		return nil
	}
	c, m := v.Connection, models[0].target.meta
	var categories map[string][]string
	// Test eligibility can expire, but the same registered account still
	// has a public catalog and previously published model capabilities.
	template := c.Registration.Template
	_, preset := providerpreset.PlatformTextProfile(template)
	if (template == cred.OfficialMiniTemplate || template == providerpreset.PlatformBailianTextSetup || preset) && c.Registration.Matches(m) {
		categories = s.modelCategories(ctx, models)
	}
	var out []ModelAbilities
	for _, row := range models {
		a := categories[row.target.model]
		if len(a) == 0 && row.text {
			a = []string{"text"}
		}
		if len(a) > 0 {
			out = append(out, ModelAbilities{Model: row.target.model, Abilities: a})
		}
	}
	return out
}

// Use only locally available public material and the member's existing scoped
// directory. This is also safe for accounts without test access.
func (s *PlatformChannels) localCategoryHints(ctx context.Context, m cred.Metadata, ids []string) map[string]DirectoryHint {
	hints := map[string]DirectoryHint{}
	if s.TextTests != nil {
		if local := s.TextTests.rates.LocalAbilities(ctx, m.Provider, ids); local != nil {
			hints = local
		}
	}
	// For a model with a complete published card, stale per-process material
	// must never add a removed endpoint back into either list.
	if index, err := d.ReadPublicCapabilities(ctx, s.Reader, m.Provider); err == nil {
		for _, id := range ids {
			if h, ok := index.Models[id]; ok {
				hints[id] = DirectoryHint(h)
			}
		}
	}
	if s.DirectoryHint != nil && ctx.Err() == nil {
		for _, id := range ids {
			hints[id] = hints[id].Merge(s.DirectoryHint(m.ConnectionID, m.Revision, id))
		}
	}
	return hints
}

// Publication is evidence for the text section only. A registration alone
// can just as easily point to an image model. No price is issued here.
func (s *PlatformChannels) hasPublishedTextPrice(ctx context.Context, t textTestTarget) bool {
	if t.meta.OrganizationID != cred.PlatformOwner || s.Reader == nil {
		return false
	}
	registered := t.source == "registered-text" && (t.preset || t.meta.Channel == cred.OfficialOpenAIChannel)
	pub, rev, err := readPlatformChannelInScope(ctx, s.Reader, t.meta.ConnectionID, registered)
	if err != nil {
		return false
	}
	if t.source == cred.OfficialMiniTemplate && t.model == miniModel {
		return rev == t.version && pub.PriceID != ""
	}
	return slices.ContainsFunc(pub.TextModels, func(item d.PlatformTextModel) bool {
		return item.Model == t.model && item.Version == t.version && item.PriceID != ""
	})
}

// Each call is scoped to a single registered account. Only the public,
// credential-free source documents can be shared across accounts.
func (s *PlatformChannels) modelCategories(ctx context.Context, models []categoryModel) map[string][]string {
	out := map[string][]string{}
	if len(models) == 0 {
		return out
	}
	m := models[0].target.meta
	var publication d.ModelAbilityPublication
	if m.OrganizationID == cred.PlatformOwner && s.Reader != nil {
		publication, _, _ = currentAbilities(ctx, s.Reader, m.ConnectionID)
	}
	ids := make([]string, 0, len(models))
	for _, row := range models {
		ids = append(ids, row.target.model)
	}
	hints := s.localCategoryHints(ctx, m, ids)
	for _, row := range models {
		t := row.target
		if t.meta != m || ctx.Err() != nil {
			continue
		}
		h := hints[t.model]
		h.Text = h.Text || row.text
		for _, g := range publication.Grants {
			if g.Model != t.model {
				continue
			}
			h = h.Merge(DirectoryHint{Generation: g.Ability == "generation", Editing: g.Ability == "editing", Vision: g.Ability == "vision"})
		}
		// A matching local success can classify an item even after restart.
		// This preliminary evidence does not prove that current pricing or
		// publication still allows use. The detail operation checks both.
		proof := func(kind string) bool {
			if s.TextTests == nil || s.TextTests.ledger == nil || !m.Enabled || !m.KeyPresent {
				return false
			}
			p, e := s.abilityProof(ctx, s.withAbility(t, kind), nil)
			return e == nil && p != ""
		}
		if m.Provider == "openai" || m.Provider == "bailian" || (s.TextTests != nil && s.TextTests.rates.SupportsAbility(m.Provider, "vision")) {
			h.Vision = h.Vision || proof("vision")
		}
		if m.Provider == "openai" || m.Provider == "bailian" || ai.PresetImageProvider(m.Provider) {
			h.Generation = h.Generation || proof("generation")
			h.Editing = h.Editing || proof("editing")
		}
		if m.OwnedGRSaiImageAccount() {
			h.Text, h.Vision = false, false
		} else {
			h.Text = h.Text || proof("")
		}
		out[t.model] = directoryAbilities(h.Text, h.Vision, h.Generation, h.Editing)
	}
	return out
}
