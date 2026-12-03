package imageagent

import (
	"slices"
	"sort"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
)

const MaxPerSlotOriginals = 16

type ImageSetSlotOriginal struct {
	TaskID     string `json:"taskId"`
	Color      string `json:"color,omitempty"`
	OriginalID string `json:"originalId"`
}

type ImageSetSlotReferences struct {
	ColorOption string                 `json:"colorOption,omitempty"`
	Selections  []ImageSetSlotOriginal `json:"selections"`
}

type imageSetSlotReferenceKey struct{ task, color string }

func (r *ImageSetSlotReferences) valid() bool {
	if r == nil || len(r.Selections) == 0 || len(r.Selections) > MaxPlanSlots ||
		r.ColorOption != "" && !canonicalImageValue(r.ColorOption) {
		return false
	}
	seen := map[imageSetSlotReferenceKey]bool{}
	for _, pick := range r.Selections {
		key := imageSetSlotReferenceKey{pick.TaskID, pick.Color}
		if !canonicalImageValue(pick.TaskID) || ValidateProvenanceAssetID(pick.OriginalID) != nil || seen[key] ||
			(r.ColorOption == "") != (pick.Color == "") || pick.Color != "" && !validImageColor(pick.Color) {
			return false
		}
		seen[key] = true
	}
	return len(r.SourceIDs()) <= MaxPerSlotOriginals
}

func (r *ImageSetSlotReferences) SourceIDs() []string {
	var ids []string
	for _, pick := range r.Selections {
		ids = append(ids, pick.OriginalID)
	}
	sort.Strings(ids)
	return slices.Compact(ids)
}

func (r *ImageSetSlotReferences) MatchesColors(options []ImageColorOption) bool {
	if !r.valid() {
		return false
	}
	if r.ColorOption == "" {
		return true
	}
	for _, option := range options {
		if option.Name != r.ColorOption || !option.Valid() {
			continue
		}
		for _, pick := range r.Selections {
			if !slices.ContainsFunc(option.Groups, func(group ImageColorGroup) bool {
				return group.Value == pick.Color && slices.Contains(group.OriginalIDs, pick.OriginalID)
			}) {
				return false
			}
		}
		return true
	}
	return false
}

// FrozenImageSetSlotReferences reconstructs source checks from actual slots.
// It deliberately does not turn the color display anchors into input IDs.
func FrozenImageSetSlotReferences(plan Plan) *ImageSetSlotReferences {
	if plan.Set == nil || !plan.Set.PerSlotReferences {
		return nil
	}
	refs := &ImageSetSlotReferences{}
	if plan.Set.ColorImages != nil {
		refs.ColorOption = plan.Set.ColorImages.Option
	}
	for _, slot := range plan.Slots {
		if slot.Recipe == nil || len(slot.SourceAssetIDs) != 1 {
			return &ImageSetSlotReferences{}
		}
		refs.Selections = append(refs.Selections, ImageSetSlotOriginal{TaskID: slot.ID, Color: slot.Recipe.Placement.Color, OriginalID: slot.SourceAssetIDs[0]})
	}
	return refs
}

func validFrozenSlotReferences(plan Plan) bool {
	refs := FrozenImageSetSlotReferences(plan)
	if refs == nil {
		return true
	}
	if !plan.Set.Source.OwnProduct || !refs.valid() || !slices.Equal(refs.SourceIDs(), plan.SourceAssetIDs) {
		return false
	}
	byID := map[string]ImageSourceObservation{}
	byHash := map[string]string{}
	var total int64
	for _, slot := range plan.Slots {
		if slot.Recipe.Quote.Provider != "grsai" || !slot.Recipe.Quote.UsesProviderUsage() || len(slot.Recipe.References) != 1 {
			return false
		}
		ref := slot.Recipe.References[0]
		if prior, ok := byID[ref.AssetID]; ok && prior != ref {
			return false
		} else if !ok {
			byID[ref.AssetID] = ref
			total += ref.Bytes
		}
		color := slot.Recipe.Placement.Color
		if prior, ok := byHash[ref.SHA256]; ok && prior != color {
			return false
		}
		byHash[ref.SHA256] = color
	}
	return total <= agentconfig.MaxSetSourceAggregateBytes
}
