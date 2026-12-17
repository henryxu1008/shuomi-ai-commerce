package imageagent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

// GalleryStoryboardVersion changes when the built-in selection policy changes.
// This is a deterministic image planning skill, not arbitrary ImageMethod text
// and not authority to call a provider.
const GalleryStoryboardVersion = "product-gallery-storyboard-v1"

type GalleryStoryboardFamily string

const (
	StoryboardGeneric   GalleryStoryboardFamily = "generic"
	StoryboardApparel   GalleryStoryboardFamily = "apparel"
	StoryboardStorage   GalleryStoryboardFamily = "storage"
	StoryboardAccessory GalleryStoryboardFamily = "accessory"
)

// GalleryStoryboardCategory takes only authoritative category labels or an
// exact, explicitly saved category attribute. Never pass a product title here.
func GalleryStoryboardCategory(category, explicitAttribute string) GalleryStoryboardFamily {
	known := func(s string) GalleryStoryboardFamily {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "鞋服", "鞋类", "鞋", "拖鞋", "服装", "鞋靴", "shoes", "footwear", "slippers", "apparel", "clothing":
			return StoryboardApparel
		case "家居收纳", "收纳", "收纳箱", "储物箱", "收纳柜", "home storage", "storage", "storage boxes", "storage organizers", "organizers":
			return StoryboardStorage
		case "小配件", "理线夹", "转接头", "转接器", "cable clips", "cable management", "adapters", "small accessories":
			return StoryboardAccessory
		}
		return StoryboardGeneric
	}
	one, other := known(category), known(explicitAttribute)
	if one != StoryboardGeneric && other != StoryboardGeneric && one != other {
		return StoryboardGeneric
	}
	if one != StoryboardGeneric {
		return one
	}
	return other
}

type GalleryStoryboardAction string

const (
	StoryboardReuse    GalleryStoryboardAction = "reuse"
	StoryboardPad      GalleryStoryboardAction = "pad"
	StoryboardCrop     GalleryStoryboardAction = "crop"
	StoryboardGenerate GalleryStoryboardAction = "offer_generation"
	StoryboardFacts    GalleryStoryboardAction = "layout_facts"
	StoryboardMissing  GalleryStoryboardAction = "missing"
)

type GalleryStoryboardOriginal struct {
	ID, SHA256, SKU string
	Common          bool
	Width, Height   int
	SquarePNG       bool // supplied by the source reader, never guessed from filename
}

type GalleryStoryboardFact struct {
	Key, Value string
	Verified   bool
}

type GalleryStoryboardCrop struct {
	Edit                      asset.DeliveryEdit
	Confirmed, PreservesMarks bool
}

type GalleryStoryboardAssessment struct {
	Purpose, OriginalID, Decision string
	Crop                          *GalleryStoryboardCrop
}

type GalleryStoryboardInput struct {
	Scope                     asset.GalleryScope
	ProductKey, PublicationID string
	ProductVersion            uint64
	SKU, Target, CoverID      string
	Category                  GalleryStoryboardFamily
	Originals                 []GalleryStoryboardOriginal
	Facts                     []GalleryStoryboardFact
	Assessments               []GalleryStoryboardAssessment
	RequireDetailChoice       bool `json:",omitempty"`
}

type GalleryStoryboardSlot struct {
	Role           asset.GalleryRole
	Purpose        string
	Action         GalleryStoryboardAction
	Reason         string
	Original       *GalleryStoryboardOriginal
	Crop           *asset.DeliveryEdit
	SuggestedTitle string
	Facts          []asset.GalleryFact
}

type GalleryStoryboard struct {
	Identity, Digest, DetailFocus string
	Family                        GalleryStoryboardFamily
	Slots                         []GalleryStoryboardSlot
}

func (p GalleryStoryboard) GenerationShots() []ImageSetSlotOriginal {
	var result []ImageSetSlotOriginal
	preset := agentconfig.GalleryInput().Image
	for _, task := range append(preset.Carousel, preset.Detail...) {
		for _, slot := range p.Slots {
			if slot.Purpose == task.ID && slot.Action == StoryboardGenerate && slot.Original != nil {
				result = append(result, ImageSetSlotOriginal{TaskID: task.ID, OriginalID: slot.Original.ID})
			}
		}
	}
	return result
}

func BuildGalleryStoryboard(in GalleryStoryboardInput) (GalleryStoryboard, error) {
	if !in.Scope.Valid() || !storyboardKey(in.ProductKey) || !storyboardKey(in.PublicationID) ||
		in.ProductVersion == 0 || in.Target != "product" || in.SKU != "" && !storyboardKey(in.SKU) ||
		len(in.Originals) == 0 || len(in.Originals) > 40 || len(in.Facts) > 30 || len(in.Assessments) > 6 {
		return GalleryStoryboard{}, ErrValidation
	}
	var plan GalleryStoryboard
	switch in.Category {
	case StoryboardApparel:
		plan.Family, plan.DetailFocus = in.Category, "fit-and-structure"
	case StoryboardStorage:
		plan.Family, plan.DetailFocus = in.Category, "open-closed"
	case StoryboardAccessory:
		plan.Family, plan.DetailFocus = in.Category, "connector-or-clip"
	case StoryboardGeneric, "":
		plan.Family, plan.DetailFocus = StoryboardGeneric, "visible-details"
	default:
		return GalleryStoryboard{}, ErrValidation
	}
	known, matched := map[string]bool{}, map[string]GalleryStoryboardOriginal{}
	for _, photo := range in.Originals {
		if !storyboardKey(photo.ID) || !agentconfig.ImageDigest(photo.SHA256) || known[photo.ID] ||
			photo.Common == (photo.SKU != "") || photo.SKU != "" && !storyboardKey(photo.SKU) ||
			photo.Width < 0 || photo.Height < 0 || photo.Width > 4096 || photo.Height > 4096 ||
			photo.SquarePNG && (photo.Width != 1024 || photo.Height != 1024) {
			return GalleryStoryboard{}, ErrValidation
		}
		known[photo.ID] = true
		if photo.Common || in.SKU != "" && photo.SKU == in.SKU {
			matched[photo.ID] = photo
		}
	}
	observed := map[string]GalleryStoryboardAssessment{}
	for _, a := range in.Assessments {
		switch a.Purpose {
		case "product_identity", "usage_scene", "structure", "detail_closeup", "product_overview", "key_benefits":
		default:
			return GalleryStoryboard{}, ErrValidation
		}
		if _, exists := observed[a.Purpose]; exists {
			return GalleryStoryboard{}, ErrValidation
		}
		switch a.Decision {
		case "covered", "recommend", "unsure", "unnecessary", "photograph":
		default:
			return GalleryStoryboard{}, ErrValidation
		}
		observed[a.Purpose] = a
	}
	roles := []GalleryStoryboardSlot{
		{Role: asset.GalleryMain, Purpose: "product_identity"},
		{Role: asset.GalleryScene, Purpose: "usage_scene", SuggestedTitle: "In context"},
		{Role: asset.GalleryBenefit, Purpose: "key_benefits", SuggestedTitle: "Product features"},
		{Role: asset.GalleryDetail, Purpose: "detail_closeup", SuggestedTitle: "A closer look"},
		{Role: asset.GallerySpecs, SuggestedTitle: "Confirmed details"},
	}
	cover := matched[in.CoverID]
	mainOriginal := ""
	for _, slot := range roles {
		slot.Action, slot.Reason = StoryboardMissing, "need_a_matching_original"
		a := observed[slot.Purpose]
		photo := matched[a.OriginalID]
		switch {
		case slot.Role == asset.GallerySpecs:
			slot.Facts = storyboardFacts(in.Facts, plan.Family)
			slot.Reason = "need_confirmed_details"
			if len(slot.Facts) > 0 && cover.ID != "" {
				slot.Action, slot.Reason, slot.Original = StoryboardFacts, "confirmed_product_fields", &cover
			}
		case slot.Role == asset.GalleryDetail && in.RequireDetailChoice:
			// A normal Chat suggestion is not the user's confirmation that
			// a particular saved original is a close-up. Leave the slot open.
		case photo.ID == "":
		case a.Decision == "covered" && !(photo.SHA256 == mainOriginal && (slot.Role == asset.GalleryScene || slot.Role == asset.GalleryDetail)):
			slot.Action, slot.Reason, slot.Original = StoryboardReuse, "existing_photo_fits", &photo
			if photo.Width > 0 && photo.Height > 0 && !photo.SquarePNG && slot.Role != asset.GalleryBenefit {
				slot.Action, slot.Reason = StoryboardPad, "keep_photo_fit_frame"
			}
		case (a.Decision == "covered" || a.Decision == "recommend") && (slot.Role == asset.GalleryBenefit || slot.Role == asset.GalleryDetail) && trustedStoryboardCrop(a.Crop, photo):
			edit := a.Crop.Edit
			slot.Action, slot.Reason, slot.Original, slot.Crop = StoryboardCrop, "confirmed_visible_crop", &photo, &edit
		case a.Decision == "recommend" && (slot.Role == asset.GalleryMain || slot.Role == asset.GalleryScene) && plan.Family != StoryboardGeneric:
			// The existing item assessment only recommends restaging a known
			// subject. An offer is not an approval, and never adds a person,
			// accessory, new angle or product property to the original request.
			slot.Action, slot.Reason, slot.Original = StoryboardGenerate, "confirm_same_view_if_needed", &photo
		}
		if slot.Role == asset.GalleryMain && slot.Original != nil && slot.Action != StoryboardGenerate {
			mainOriginal = slot.Original.SHA256
		}
		plan.Slots = append(plan.Slots, slot)
	}
	// Identity is stable for the same original SKU, message and contract.
	// Accepted candidate bytes and source completeness belong to the Basis,
	// which can change while this identity remains authorized.
	identity, err := json.Marshal(struct {
		Version, Layout, Product, Publication, SKU, Target string
		Scope                                              asset.GalleryScope
		VersionNumber                                      uint64
		Family                                             GalleryStoryboardFamily
		Roles                                              []asset.GalleryRole
	}{GalleryStoryboardVersion, asset.GalleryStoryboardLayoutIdentity, in.ProductKey, in.PublicationID, in.SKU, in.Target,
		in.Scope, in.ProductVersion, plan.Family, asset.GalleryRoles()})
	if err != nil {
		return GalleryStoryboard{}, err
	}
	scopeDigest := sha256.Sum256(identity)
	plan.Identity = hex.EncodeToString(scopeDigest[:])
	raw, err := json.Marshal(struct {
		Version string
		Subject GalleryStoryboardInput
		Plan    GalleryStoryboard
	}{GalleryStoryboardVersion, in, plan})
	if err != nil {
		return GalleryStoryboard{}, err
	}
	digest := sha256.Sum256(raw)
	plan.Digest = hex.EncodeToString(digest[:])
	return plan, nil
}

func storyboardKey(s string) bool {
	return s != "" && len(s) <= 128 && s == strings.TrimSpace(s) && !strings.ContainsAny(s, "\x00\r\n")
}

func trustedStoryboardCrop(c *GalleryStoryboardCrop, p GalleryStoryboardOriginal) bool {
	return c != nil && c.Confirmed && c.PreservesMarks && c.Edit.Operation == asset.DeliveryCrop &&
		c.Edit.X >= 0 && c.Edit.X <= p.Width && c.Edit.Y >= 0 && c.Edit.Y <= p.Height &&
		c.Edit.Side >= 1024 && c.Edit.Side <= p.Width-c.Edit.X && c.Edit.Side <= p.Height-c.Edit.Y
}

var storyboardMeasurement = map[string]*regexp.Regexp{
	"length": regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?[ ]?(?:mm|cm|m|in|inch|ft)$`),
	"volume": regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?[ ]?(?:ml|mL|L|l)$`),
	"weight": regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?[ ]?(?:kg|g|lb|lbs|oz)$`),
}

func storyboardFacts(facts []GalleryStoryboardFact, family GalleryStoryboardFamily) []asset.GalleryFact {
	type field struct {
		key, label string
		dimension  string
	}
	byFamily := map[GalleryStoryboardFamily][]field{
		StoryboardApparel:   {{"size", "Size", ""}},
		StoryboardStorage:   {{"width", "Width", "length"}, {"height", "Height", "length"}, {"depth", "Depth", "length"}, {"capacity", "Capacity", "volume"}, {"load", "Rated load", "weight"}},
		StoryboardAccessory: {{"connector", "Connector", ""}, {"cable-diameter", "Cable diameter", "length"}, {"compatibility", "Compatibility", ""}, {"width", "Width", "length"}},
		StoryboardGeneric:   {{"size", "Size", ""}},
	}
	fields := append(append([]field(nil), byFamily[family]...), field{"material", "Material", ""}, field{"color", "Color", ""})
	var approved []asset.GalleryFact
	for _, f := range fields {
		var value string
		certain := true
		for _, source := range facts {
			if source.Key != f.key {
				continue
			}
			if !source.Verified || value != "" && value != source.Value {
				certain = false
			}
			value = source.Value
		}
		line := asset.GalleryFact{Label: f.label, Value: value}
		if certain && asset.ValidGalleryFact(line) && (f.dimension == "" || storyboardMeasurement[f.dimension].MatchString(value)) {
			approved = append(approved, line)
		}
		if len(approved) == 3 {
			break
		}
	}
	return approved
}
