package httpapi

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
)

// The marker is written by the server on the new immutable save. It is not
// in the upload/prepare contract; older messages and jobs keep their plan.
type frozenOwnStoryboard struct {
	ownIntakeInput
	Policy string `json:"galleryStoryboardPolicy,omitempty"`
}

func frozenStoryboardPolicy(record *workstore.OwnIntakeRecord) (string, bool) {
	if record == nil {
		return "", false
	}
	var stored frozenOwnStoryboard
	if json.Unmarshal([]byte(record.Input), &stored) != nil {
		return "", false
	}
	return stored.Policy, stored.Policy == "" || stored.Policy == imageagent.GalleryStoryboardVersion
}

type savedStoryboard struct {
	Policy          string                             `json:"policy"`
	Family          imageagent.GalleryStoryboardFamily `json:"family"`
	Digest          string                             `json:"digest"`
	Slots           []savedStoryboardSlot              `json:"slots"`
	identity        string
	generation      []imageagent.ImageSetSlotOriginal
	detailOriginals []asset.GalleryDetailOriginal
}

type savedStoryboardSlot struct {
	Role     asset.GalleryRole                  `json:"role"`
	Action   imageagent.GalleryStoryboardAction `json:"action"`
	Reason   string                             `json:"reason"`
	Image    string                             `json:"image,omitempty"`
	Title    string                             `json:"title,omitempty"`
	Facts    []asset.GalleryFact                `json:"facts,omitempty"`
	original *imageagent.GalleryStoryboardOriginal
	crop     *asset.DeliveryEdit
}

// buildSavedStoryboard accepts only the current product owner's published
// version and the original accepted photo set. URLs are display pointers;
// private package proofs check the managed source ID and content hash again.
func buildSavedStoryboard(card workstore.OwnDraftCard, source collection.Source, product catalog.ProductSnapshot, cover string, gallery *savedGallery,
	photos []collection.OwnIntakeImage, proposal intake.Proposal) (*savedStoryboard, error) {
	in := imageagent.GalleryStoryboardInput{
		Scope: asset.GalleryScope{TenantID: card.Scope.OrganizationID, ActorID: card.Scope.ActorID, MemberID: card.Member,
			ConversationID: card.Conversation, MessageID: card.Message},
		ProductKey: source.ProductKey, PublicationID: source.PublicationID, ProductVersion: source.Version, Target: "product", RequireDetailChoice: true,
	}
	in.Category, in.Facts = galleryStoryboardProductFacts(product)
	ids := map[string]string{}
	urls := map[string]string{}
	for _, photo := range photos {
		if !slices.Contains(gallery.Originals, photo.URL) || !slices.ContainsFunc(proposal.Photos, func(c intake.PhotoChoice) bool {
			return c.ID == photo.Hash && c.Use == "common"
		}) {
			continue
		}
		var found catalog.Image
		authorized := false
		for _, media := range product.Images {
			if media.URL == photo.URL && !media.Trace.IsInferred && !media.Trace.NeedsReview {
				found, authorized = media, true
				break
			}
		}
		if !authorized {
			continue
		}
		id := collection.StableID(in.Scope.TenantID, source.PublicationID, "source-image", photo.URL)
		if ids[photo.URL] != "" {
			return nil, asset.ErrGalleryChanged
		}
		ids[photo.URL], urls[id] = id, photo.URL
		width, height := found.Width, found.Height
		if width < 1 || height < 1 || width > 4096 || height > 4096 {
			width, height = 0, 0
		}
		in.Originals = append(in.Originals, imageagent.GalleryStoryboardOriginal{ID: id, SHA256: photo.Hash, Common: true, Width: width, Height: height})
	}
	in.CoverID = ids[cover]
	for _, shot := range gallery.Shots {
		in.Assessments = append(in.Assessments, imageagent.GalleryStoryboardAssessment{Purpose: shot.Purpose, OriginalID: ids[shot.Image], Decision: shot.Decision})
	}
	plan, err := imageagent.BuildGalleryStoryboard(in)
	if err != nil {
		return nil, err
	}
	view := &savedStoryboard{Policy: imageagent.GalleryStoryboardVersion, Digest: plan.Digest, Family: plan.Family, identity: plan.Identity, generation: plan.GenerationShots()}
	// Only consider the common original photos accepted into this exact
	// publication. Do not use a different SKU, URL alias of the cover or
	// the designated main source. The current delivered (possibly generated)
	// main file gets a second independent hash check in the Asset owner.
	if len(product.Images) > 0 && ids[product.Images[0].URL] != "" {
		coverHash := ""
		blocked := map[string]bool{}
		for _, photo := range photos {
			if photo.URL == product.Images[0].URL {
				coverHash = photo.Hash
				blocked[photo.Hash] = true
			}
			for _, shot := range gallery.Shots {
				if shot.Purpose == "product_identity" && shot.Image == photo.URL {
					blocked[photo.Hash] = true
				}
			}
		}
		if coverHash != "" {
			seen := map[string]bool{}
			originals := map[string]imageagent.GalleryStoryboardOriginal{}
			for _, original := range in.Originals {
				originals[urls[original.ID]] = original
			}
			for index, url := range gallery.Originals {
				original := originals[url]
				if original.ID == "" || !original.Common || blocked[original.SHA256] || seen[original.SHA256] {
					continue
				}
				seen[original.SHA256] = true
				view.detailOriginals = append(view.detailOriginals, asset.GalleryDetailOriginal{
					Input: asset.GalleryInput{OriginalID: original.ID, SHA256: original.SHA256}, Image: url, Number: index + 1,
				})
			}
		}
	}
	for _, slot := range plan.Slots {
		projected := savedStoryboardSlot{Role: slot.Role, Action: slot.Action, Reason: slot.Reason,
			Title: slot.SuggestedTitle, Facts: slot.Facts, original: slot.Original, crop: slot.Crop}
		if slot.Original != nil {
			projected.Image = urls[slot.Original.ID]
		}
		view.Slots = append(view.Slots, projected)
	}
	return view, nil
}

// CategoryPath is used only when the authoritative product does not mark it
// for review. Own-intake commonly has no path; an exact saved attribute is
// useful then. Conflicts remain generic. We never inspect the sales title.
func galleryStoryboardProductFacts(p catalog.ProductSnapshot) (imageagent.GalleryStoryboardFamily, []imageagent.GalleryStoryboardFact) {
	category := imageagent.StoryboardGeneric
	if p.Review == nil || !p.Review.NeedsReview {
		for _, label := range p.CategoryPath {
			family := imageagent.GalleryStoryboardCategory(label, "")
			if family == imageagent.StoryboardGeneric {
				continue
			}
			if category != imageagent.StoryboardGeneric && category != family {
				return imageagent.StoryboardGeneric, galleryStoryboardFacts(p.Attributes)
			}
			category = family
		}
	}
	for _, attr := range p.Attributes {
		switch strings.ToLower(strings.TrimSpace(attr.Name)) {
		case "category", "product type", "product category", "类目", "品类", "商品类型":
			if attr.Trace.IsInferred || attr.Trace.NeedsReview {
				continue
			}
			family := imageagent.GalleryStoryboardCategory("", attr.Value)
			if family == imageagent.StoryboardGeneric {
				continue
			}
			if category != imageagent.StoryboardGeneric && category != family {
				return imageagent.StoryboardGeneric, galleryStoryboardFacts(p.Attributes)
			}
			category = family
		}
	}
	return category, galleryStoryboardFacts(p.Attributes)
}

func galleryStoryboardFacts(attrs []catalog.Attribute) []imageagent.GalleryStoryboardFact {
	fields := map[string]string{
		"material": "material", "材质": "material", "color": "color", "colour": "color", "颜色": "color",
		"size": "size", "尺码": "size", "width": "width", "宽度": "width", "height": "height", "高度": "height",
		"depth": "depth", "深度": "depth", "capacity": "capacity", "容量": "capacity",
		"rated load": "load", "额定承重": "load", "connector": "connector", "接口": "connector",
		"cable diameter": "cable-diameter", "适用线径": "cable-diameter", "compatibility": "compatibility", "适配型号": "compatibility",
	}
	var result []imageagent.GalleryStoryboardFact
	for _, attr := range attrs {
		key := fields[strings.ToLower(strings.TrimSpace(attr.Name))]
		if key == "" {
			continue
		}
		value := strings.TrimSpace(attr.Value)
		if len(value) > 43 {
			continue
		}
		result = append(result, imageagent.GalleryStoryboardFact{Key: key, Value: value, Verified: !attr.Trace.IsInferred && !attr.Trace.NeedsReview})
	}
	// Catalog canonicalizes attribute order. Sorting here keeps the storyboard
	// stable even if a legitimate reader presents an equivalent property list.
	slices.SortFunc(result, func(a, b imageagent.GalleryStoryboardFact) int {
		if byKey := strings.Compare(a.Key, b.Key); byKey != 0 {
			return byKey
		}
		if byValue := strings.Compare(a.Value, b.Value); byValue != 0 {
			return byValue
		}
		if a.Verified == b.Verified {
			return 0
		}
		if a.Verified {
			return -1
		}
		return 1
	})
	return result
}

func galleryStoryboardBasis(src asset.GallerySource, story *savedStoryboard, own, candidates map[string]*asset.GalleryInput) asset.GalleryBasis {
	basis := asset.GalleryBasis{Source: src, StoryboardDigest: story.Digest, StoryboardIdentity: story.identity}
	for _, shot := range story.Slots {
		slot := asset.GalleryBasisSlot{Role: shot.Role, LayoutTitle: shot.Title, Facts: shot.Facts}
		if original := own[shot.Image]; original != nil && shot.original != nil &&
			original.OriginalID == shot.original.ID && original.SHA256 == shot.original.SHA256 {
			switch shot.Action {
			case imageagent.StoryboardReuse, imageagent.StoryboardPad, imageagent.StoryboardFacts:
				slot.Input = original
			case imageagent.StoryboardCrop:
				if shot.crop != nil {
					cropped := *original
					cropped.Crop = shot.crop
					slot.Input = &cropped
				}
			case imageagent.StoryboardGenerate:
				purpose := map[asset.GalleryRole]string{asset.GalleryMain: "product_identity", asset.GalleryScene: "usage_scene"}[shot.Role]
				if c := candidates[purpose]; c != nil && c.OriginalID == original.OriginalID {
					slot.Input = c
				}
			}
		}
		basis.Slots = append(basis.Slots, slot)
	}
	for _, photo := range story.detailOriginals {
		if original := own[photo.Image]; original != nil && original.OriginalID == photo.Input.OriginalID && original.SHA256 == photo.Input.SHA256 {
			basis.DetailOriginals = append(basis.DetailOriginals, photo)
		}
	}
	return basis
}

func galleryStoryboardShots(g *savedGallery) {
	for i, shot := range g.Shots {
		if shot.Decision == "recommend" {
			g.Shots[i].Decision = "unnecessary"
		}
		for _, slot := range g.Storyboard.Slots {
			purpose := map[asset.GalleryRole]string{
				asset.GalleryMain: "product_identity", asset.GalleryScene: "usage_scene",
				asset.GalleryBenefit: "key_benefits", asset.GalleryDetail: "detail_closeup",
			}[slot.Role]
			if purpose != shot.Purpose {
				continue
			}
			switch slot.Action {
			case imageagent.StoryboardGenerate:
				g.Shots[i].Decision, g.Shots[i].Image = "recommend", slot.Image
			case imageagent.StoryboardReuse, imageagent.StoryboardPad, imageagent.StoryboardCrop:
				g.Shots[i].Decision, g.Shots[i].Image = "covered", slot.Image
			default:
				g.Shots[i].Decision, g.Shots[i].Image = "photograph", ""
			}
			break
		}
	}
}
