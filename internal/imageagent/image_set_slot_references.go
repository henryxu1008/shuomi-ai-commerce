package imageagent

import (
	"slices"
	"sort"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
)

const MaxPerSlotOriginals = 16

type ImageSetSlotOriginal struct {
	TaskID      string   `json:"taskId"`
	Color       string   `json:"color,omitempty"`
	OriginalID  string   `json:"originalId,omitempty"`
	OriginalIDs []string `json:"originalIds,omitempty"`
}

type ImageSetSlotReferences struct {
	ColorOption string                 `json:"colorOption,omitempty"`
	Selections  []ImageSetSlotOriginal `json:"selections"`
}

type imageSetSlotReferenceKey struct{ task, color string }

func (p ImageSetSlotOriginal) orderedIDs() []string {
	if p.OriginalID != "" {
		return []string{p.OriginalID}
	}
	return p.OriginalIDs
}

func imageSetSlotOriginal(task, color string, ids []string) ImageSetSlotOriginal {
	pick := ImageSetSlotOriginal{TaskID: task, Color: color}
	if len(ids) == 1 {
		pick.OriginalID = ids[0]
	} else {
		pick.OriginalIDs = slices.Clone(ids)
	}
	return pick
}

func validImageSetOriginals(single string, multiple []string) bool {
	if single != "" {
		return multiple == nil && ValidateProvenanceAssetID(single) == nil
	}
	if len(multiple) < 2 || len(multiple) > agentconfig.MaxSetSourceReferences {
		return false
	}
	seen := map[string]bool{}
	for _, id := range multiple {
		if ValidateProvenanceAssetID(id) != nil || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (r *ImageSetSlotReferences) valid() bool {
	if r == nil || len(r.Selections) == 0 || len(r.Selections) > MaxPlanSlots ||
		r.ColorOption != "" && !canonicalImageValue(r.ColorOption) {
		return false
	}
	seen := map[imageSetSlotReferenceKey]bool{}
	for _, pick := range r.Selections {
		key := imageSetSlotReferenceKey{pick.TaskID, pick.Color}
		if !canonicalImageValue(pick.TaskID) || !validImageSetOriginals(pick.OriginalID, pick.OriginalIDs) || seen[key] ||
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
		ids = append(ids, pick.orderedIDs()...)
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
			index := slices.IndexFunc(option.Groups, func(group ImageColorGroup) bool { return group.Value == pick.Color })
			if index < 0 {
				return false
			}
			for _, id := range pick.orderedIDs() {
				if !slices.Contains(option.Groups[index].OriginalIDs, id) {
					return false
				}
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
		if slot.Recipe == nil || len(slot.SourceAssetIDs) == 0 {
			return &ImageSetSlotReferences{}
		}
		refs.Selections = append(refs.Selections, imageSetSlotOriginal(slot.ID, slot.Recipe.Placement.Color, slot.SourceAssetIDs))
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
		if !slot.Recipe.Quote.AllowsProductImageSlotReferences() || len(slot.Recipe.References) > slot.Recipe.Quote.ProductImageReferenceLimit() {
			return false
		}
		color := slot.Recipe.Placement.Color
		slotHashes := map[string]bool{}
		for _, ref := range slot.Recipe.References {
			if prior, ok := byID[ref.AssetID]; ok && prior != ref {
				return false
			} else if !ok {
				byID[ref.AssetID] = ref
				total += ref.Bytes
			}
			if prior, ok := byHash[ref.SHA256]; ok && prior != color || slotHashes[ref.SHA256] {
				return false
			}
			byHash[ref.SHA256] = color
			slotHashes[ref.SHA256] = true
		}
	}
	return total <= agentconfig.MaxSetSourceAggregateBytes
}
