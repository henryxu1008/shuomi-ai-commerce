package testrates

import (
	"context"
	"crypto/sha256"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// ReadPublicAbilities reads anonymous documents into a private scratch book.
// A partial or failed observation never replaces a verified capability set.
// No directory, account metadata, quote or readiness flows into this result.
func (c *Catalog) ReadPublicAbilities(ctx context.Context, provider string, models []string, allow func(context.Context, string) bool) (map[string]DirectoryHint, bool) {
	if c == nil || c.books[provider] == nil || allow == nil || len(models) == 0 || len(models) > PublicAbilityBatch {
		return nil, false
	}
	scratch := New(c.client.Transport)
	b := scratch.books[provider]
	active := func(ctx context.Context) bool {
		for _, id := range models {
			if ctx.Err() == nil && validPublicID(id) && allow(ctx, id) {
				return true
			}
		}
		return false
	}
	if !active(ctx) {
		return nil, false
	}
	complete := true
	var out map[string]DirectoryHint
	switch provider {
	case "openai":
		doc, why := scratch.fetch(ctx, openAIURL, 256<<10, active)
		if why != "" {
			return nil, false
		}
		out = scratch.openAIPublicAbilities(ctx, doc, models, allow)
	case "bailian":
		doc, why := scratch.fetch(ctx, bailianURL, 2<<20, active)
		if why != "" {
			return nil, false
		}
		b.keepSheet(doc, scratch.now(), sha256.Sum256(doc))
		out = scratch.LocalAbilities(ctx, provider, models)
		for _, h := range out {
			if h.Text && !h.Vision {
				detail, _ := scratch.fetch(ctx, bailianVisionURL, 256<<10, active)
				supported := bailianVisionModels(detail)
				for _, id := range models {
					h := out[id]
					if supported[id] {
						h.Text, h.Vision = true, true
						out[id] = h
					} else if len(supported) == 0 && h.Text && !h.Vision {
						delete(out, id)
					}
				}
				break
			}
		}
	default:
		// A single vendor sheet can contain only image or only text rows.
		// Share the exact bytes, and keep working when either parser has no rows.
		scratch.documents = make(map[string][]byte)
		if providerpreset.OfficialTextPriceURL(provider) != "" {
			_, why := scratch.loadPublic(ctx, b, provider, active)
			complete = why == ""
			for _, model := range models {
				if needsVisionCompanion(provider, b.public[model]) {
					complete = scratch.supplementVision(ctx, b, provider, active) == "" && complete
					break
				}
			}
		}
		if ai.PresetImageProvider(provider) {
			_, why := scratch.loadImages(ctx, b, provider, active)
			complete = complete && why == ""
		}
		out = scratch.LocalAbilities(ctx, provider, models)
	}
	for id := range out {
		if ctx.Err() != nil || !validPublicID(id) || !allow(ctx, id) {
			delete(out, id)
		}
	}
	return out, complete
}

const PublicAbilityBatch = 16

func (c *Catalog) openAIPublicAbilities(ctx context.Context, doc []byte, models []string, allow func(context.Context, string) bool) map[string]DirectoryHint {
	md, images := parseOpenAI(doc), openAIImageCandidates(doc)
	details := map[string][]byte{}
	out := map[string]DirectoryHint{}
	for _, id := range models {
		if !validPublicID(id) || ctx.Err() != nil || !allow(ctx, id) {
			continue
		}
		var scope priceScope
		slug, rate := imagePriceRow(images, id)
		image := slug != ""
		var row Price
		if !image {
			var found bool
			row, found = scope.openAIRow(md, id)
			if !found {
				continue
			}
			slug = row.Model
		}
		if !openAISlug.MatchString(slug) {
			continue
		}
		detail, read := details[slug]
		if !read {
			detail, _ = c.fetch(ctx, "https://developers.openai.com/api/docs/models/"+slug+".md", 256<<10, func(ctx context.Context) bool { return allow(ctx, id) })
			details[slug] = detail
		}
		if len(detail) == 0 {
			continue
		}
		if image {
			card := parseOpenAI(detail)
			g, gen := card.imageSnapshot(slug, "generation", rate)
			e, edit := card.imageSnapshot(slug, "editing", rate)
			scope.modalities.abilities = DirectoryHint{Generation: gen && (slug == id || id == g), Editing: edit && (slug == id || id == e)}
		} else if _, ok := scope.verifyOpenAI(row, detail, id); !ok {
			continue
		}
		if h := scope.modalities.abilities; h != (DirectoryHint{}) {
			out[id] = h
		}
	}
	return out
}
