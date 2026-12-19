package httpapi

import (
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// Capture only identities approved in the original saved message. The media
// owner verifies the uploader, length and digest again on preview and commit.
func (s *savedScene) bindSelection(org string, g *imageagent.GalleryStage, cmd *asset.ImageSetCommand) bool {
	if s == nil || s.Gallery == nil || g.Redo != nil || len(g.Shots) == 0 || (len(g.Shots) > 1) != (g.Preview != nil) ||
		cmd.ActionID != s.ApprovalKey || cmd.ExpectedHead != (asset.ImageInventoryHead{}) || len(cmd.Choices) == 0 {
		return false
	}
	seen := map[string]bool{}
	for i, c := range cmd.Choices {
		if c.Presentation != (asset.ImagePresentation{Group: "carousel", Order: i + 1}) || c.OfficialPlacement != nil || c.GenericHead != nil || c.ManualMedia != nil {
			return false
		}
		switch c.Kind {
		case "source":
			if c != (asset.ImageSetChoice{Kind: "source", SourceID: c.SourceID, Presentation: c.Presentation}) || seen["source:"+c.SourceID] {
				return false
			}
			seen["source:"+c.SourceID] = true
			var ref *asset.ManualImageReference
			for _, img := range s.media {
				if slices.Contains(s.Gallery.Originals, img.URL) && collection.StableID(org, s.PublicationID, "source-image", img.URL) == c.SourceID {
					if ref != nil {
						return false
					}
					ref = &asset.ManualImageReference{Hash: img.Hash, Bytes: img.Bytes}
				}
			}
			if ref == nil || !ref.Valid() {
				return false
			}
			cmd.Choices[i] = asset.ImageSetChoice{Kind: "manual", ManualMedia: ref, Presentation: c.Presentation}
		case "generated":
			if seen[c.SlotID] || !slices.ContainsFunc(g.Shots, func(shot imageagent.ImageSetSlotOriginal) bool { return shot.TaskID == c.SlotID }) {
				return false
			}
			seen[c.SlotID] = true
		default:
			return false
		}
	}
	return true
}
