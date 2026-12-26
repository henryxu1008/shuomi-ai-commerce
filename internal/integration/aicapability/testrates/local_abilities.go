package testrates

import (
	"context"
	"crypto/sha256"
	"time"
)

// Retain only publicly named modalities from the existing detail read.
// An alias matches its published default snapshot, never a guessed date.
type openAIModalities struct {
	snapshot  string
	detail    [sha256.Size]byte
	abilities DirectoryHint
}

func (b *book) keepSheet(doc []byte, start time.Time, digest [sha256.Size]byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// Lists must see a coherent sheet and its matching details.
	if b.digest != digest {
		b.openAIModalities = nil
		b.rows = make(map[string]Observation)
		b.commerceRows = nil
		b.digest = digest
	}
	b.mediaSheet, b.mediaAt = doc, start
}

func (h DirectoryHint) Merge(o DirectoryHint) DirectoryHint {
	return DirectoryHint{
		Text: h.Text || o.Text, Vision: h.Vision || o.Vision,
		Generation: h.Generation || o.Generation, Editing: h.Editing || o.Editing,
	}
}

// LocalAbilities projects only the supplied exact IDs from public material
// already read by the directory or by ordinary price refresh. A document can
// still describe modalities after the one-minute price offer expires. Never
// touch the fetch lock, refresh an offer, or return a price from this path.
func (c *Catalog) LocalAbilities(ctx context.Context, provider string, models []string) map[string]DirectoryHint {
	return c.LocalAbilitiesWithIndex(ctx, provider, models, nil)
}

// LocalAbilitiesWithIndex gives a verified card priority over a generic
// image tariff. A new card can remove an endpoint, even before maintenance.
func (c *Catalog) LocalAbilitiesWithIndex(ctx context.Context, provider string, models []string, index map[string]DirectoryHint) map[string]DirectoryHint {
	out := map[string]DirectoryHint{}
	if c == nil || len(models) == 0 || c.books[provider] == nil || ctx.Err() != nil {
		return out
	}
	b := c.books[provider]
	b.mu.RLock()
	doc, public, hints, images := b.mediaSheet, b.public, b.hints, b.images
	for _, id := range models {
		h := hints[id].Merge(images.hints[id])
		if price, ok := public[id]; ok && price.Input > 0 && price.Output > 0 && hints[id] == (DirectoryHint{}) {
			h.Text = true
		}
		h.Generation = h.Generation || images.rows[rateKey(id, "generation")].Valid()
		h.Editing = h.Editing || images.rows[rateKey(id, "editing")].Valid()
		if h == (DirectoryHint{}) {
			h = index[id]
		}
		if b.bailianVision != nil && provider == "bailian" {
			h.Vision = b.bailianVision[id]
		}
		if b.bailianVision[id] {
			h.Text, h.Vision = true, true
		}
		for slug, details := range b.openAIModalities {
			if id == slug || id == details.snapshot {
				h = details.abilities
			}
		}
		if h != (DirectoryHint{}) {
			out[id] = h
		}
	}
	b.mu.RUnlock()
	if len(doc) == 0 {
		return out
	}

	var md openAIDoc
	var candidates map[string]ImageTokenRate
	var tabs, vision []bailianTab
	var amounts map[string]int64
	if provider == "openai" {
		md, candidates = parseOpenAI(doc), openAIImageCandidates(doc)
	} else if provider == "bailian" {
		tabs, vision, amounts = bailianSheet(doc), bailianVisionSheet(doc), bailianImages(doc)
	} else {
		return out
	}
	for _, id := range models {
		if ctx.Err() != nil {
			return map[string]DirectoryHint{}
		}
		h := out[id]
		var scope priceScope
		if provider == "openai" {
			if _, ok := candidates[id]; ok {
				// A verified endpoint list narrows the general image tariff.
				if !h.Generation && !h.Editing {
					h.Generation, h.Editing = true, true
				}
			} else if p, ok := scope.openAIRow(md, id); ok && p.Model == id {
				h.Text = true
			}
		} else {
			if amounts[id] > 0 {
				h.Generation, h.Editing = true, true
			}
			if _, ok := scope.bailianRow(tabs, id); ok {
				h.Text = true
			}
			if _, ok := scope.bailianRow(vision, id); ok {
				h.Vision = true
			}
		}
		if h != (DirectoryHint{}) {
			out[id] = h
		}
	}
	return out
}
