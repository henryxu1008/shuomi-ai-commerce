package imageagent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
)

const ImageTextPolicyVersion = "image-reviewed-text-v1"

// A new composition policy changes the prompt bytes, not the image-set protocol.
const (
	imageSetCompositionPromptV2 = "product-image-set-prompt-v2"
	imageSetCompositionPromptV3 = "product-image-set-prompt-v3"
	galleryMarksPromptV1        = "product-image-gallery-marks-v1"
)

func validImageSetPromptVersion(version string) bool {
	return version == ImageSetSchema || version == imageSetCompositionPromptV2 || version == imageSetCompositionPromptV3 || version == galleryMarksPromptV1
}

type ImageTextReviewReference struct {
	ID       string `json:"proposalId"`
	Revision uint64 `json:"revision,string"`
}

type ImageTextSelection struct {
	Mode    string                    `json:"mode"`
	Review  *ImageTextReviewReference `json:"review,omitempty"`
	TaskIDs []string                  `json:"taskIds,omitempty"`
}

// This is an execution-input snapshot. Product Review remains the content owner.
type ImageTextReviewCopy struct {
	Review                                          ImageTextReviewReference
	ProductID, PublicationID, Language, OriginRunID string
	Version                                         uint64 `json:",string"`
	ModeSnapshot                                    agent.ModeSnapshotRef
	Lines                                           []string
}

type ImageTextBinding struct {
	PolicyVersion, Mode, Language string
	Copy                          *ImageTextReviewCopy `json:",omitempty"`
	TaskIDs                       []string             `json:",omitempty"`
}

type ImageTextReviewReader interface {
	ReadConfirmedImageText(context.Context, ExecutionIdentity, ImageTextReviewReference) (ImageTextReviewCopy, error)
}

func (r ImageTextReviewReference) Valid() bool {
	return agentconfig.UUID(r.ID) && r.Revision > 0 && r.Revision <= 1<<63-1
}

func (s *ImageTextSelection) Valid() bool {
	if s == nil {
		return false
	}
	if s.Mode == "none" {
		return s.Review == nil && len(s.TaskIDs) == 0
	}
	if s.Mode != "reviewed" || s.Review == nil || !s.Review.Valid() || len(s.TaskIDs) == 0 || len(s.TaskIDs) > MaxPlanSlots {
		return false
	}
	seen := map[string]bool{}
	for _, id := range s.TaskIDs {
		if !canonicalImageValue(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func imageTextLanguageValid(language string) bool {
	return slices.Contains([]string{"en", "zh", "es", "fr", "de", "ja"}, language)
}

// Human-reviewed copy is rendered as JSON literal strings, so ordinary quote
// punctuation is valid.
func validReviewedImageText(value string) bool {
	if value == "" || value != strings.TrimSpace(value) || utf8.RuneCountInString(value) > 32 || !agentconfig.ValidSetText(value, 128) {
		return false
	}
	if strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 || strings.ContainsAny(value, "<>`\\[]{}") {
		return false
	}
	lower := strings.ToLower(value)
	return !strings.Contains(lower, "://") && !strings.Contains(lower, "www.") && !strings.Contains(lower, "data:")
}

func (b *ImageTextBinding) Valid(source ImageSourceBinding) bool {
	if b == nil || b.PolicyVersion != ImageTextPolicyVersion || !imageTextLanguageValid(b.Language) {
		return false
	}
	if b.Mode == "none" {
		return b.Copy == nil && len(b.TaskIDs) == 0
	}
	c := b.Copy
	if b.Mode != "reviewed" || c == nil || !(&ImageTextSelection{Mode: b.Mode, Review: &c.Review, TaskIDs: b.TaskIDs}).Valid() || c.ProductID != source.ProductID || c.Version != source.EffectiveVersion || !canonicalImageValue(c.PublicationID) || c.Version == source.OriginalVersion && c.PublicationID != source.OriginalPublicationID || c.Language != b.Language || !agentconfig.UUID(c.OriginRunID) || !c.ModeSnapshot.Valid() || len(c.Lines) < 1 || len(c.Lines) > 2 {
		return false
	}
	for _, line := range c.Lines {
		if !validReviewedImageText(line) {
			return false
		}
	}
	return true
}

func (s *Service) resolveImageText(ctx context.Context, identity ExecutionIdentity, selection *ImageTextSelection, source ImageSetPreparation, language string) (*ImageTextBinding, error) {
	if !selection.Valid() || !imageTextLanguageValid(language) {
		return nil, ErrValidation
	}
	b := &ImageTextBinding{PolicyVersion: ImageTextPolicyVersion, Mode: selection.Mode, Language: language, TaskIDs: slices.Clone(selection.TaskIDs)}
	if selection.Mode == "reviewed" {
		if s.imageSets.ConfirmedCopy == nil {
			return nil, ErrCommandBlocked
		}
		copy, err := s.imageSets.ConfirmedCopy.ReadConfirmedImageText(ctx, identity, *selection.Review)
		if err != nil {
			return nil, err
		}
		if copy.Review != *selection.Review || copy.PublicationID != source.EffectivePublicationID {
			return nil, ErrRevisionConflict
		}
		copy.Lines = slices.Clone(copy.Lines)
		b.Copy = &copy
	}
	if !b.Valid(source.Source) {
		return nil, ErrRevisionConflict
	}
	return b, nil
}

func imageTextLines(b *ImageTextBinding, slotID string) []string {
	if b != nil && b.Mode == "reviewed" && b.Copy != nil && slices.Contains(b.TaskIDs, slotID) {
		return slices.Clone(b.Copy.Lines)
	}
	return nil
}

func imageTextPrompt(product ProductContextRef, brief string, recipe *ImageSlotRecipe) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Create one finished commercial product photograph from the reference photos. Preserve the actual product, shape, color, material and proportions. Product grounding (never render this as text): %s. Product type: %s. ", product.Title, product.ProductType)
	keys := make([]string, 0, len(product.Attributes))
	for key := range product.Attributes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	// New multi-reference plans use the same directions across channels.
	// Rebuilding an earlier version must reproduce its frozen prompt.
	multipleProductReferences := len(recipe.References) > 1 &&
		(recipe.PromptVersion == imageSetCompositionPromptV3 || recipe.Quote.UsesPlatformProductImageDefault())
	hasTaskComposition := recipe.PromptVersion == imageSetCompositionPromptV2 || recipe.PromptVersion == imageSetCompositionPromptV3 || recipe.PromptVersion == galleryMarksPromptV1
	if recipe.Placement.Color != "" {
		if multipleProductReferences {
			fmt.Fprintf(&b, "Selected color: %s. All references must depict this color. ", recipe.Placement.Color)
		} else {
			fmt.Fprintf(&b, "Selected color: %s. The single reference and this color apply to this image. ", recipe.Placement.Color)
		}
	}
	if multipleProductReferences {
		b.WriteString("Use the first photo as the primary reference for the actual product and viewpoint. Use the remaining photos to confirm details of the same product. Do not combine multiple products or invent details that are not supported by the references. ")
	}
	for _, key := range keys {
		if recipe.Placement.Color != "" && key != "材质" && !strings.EqualFold(key, "material") {
			continue
		}
		switch strings.ToLower(key) {
		case "产品尺寸", "尺寸", "规格", "规格尺寸", "材质", "颜色", "容量", "size", "dimensions", "material", "color", "capacity":
			if agentconfig.ValidSetText(product.Attributes[key], 512) && !strings.Contains(product.Attributes[key], "://") {
				fmt.Fprintf(&b, "Confirmed %s: %s. ", key, product.Attributes[key])
			}
		}
	}
	if hasTaskComposition {
		writeImageTaskComposition(&b, brief, recipe)
	} else {
		// Existing plans still validate against their exact frozen prompt bytes.
		fmt.Fprintf(&b, "Visual task: %s; direction: %s. Background: %s. Target text language: %s. One large product, generous whitespace. No table, grid, document, information panel or leader-line labels. ", recipe.Purpose, brief, recipe.Background, recipe.Language)
	}
	if recipe.Composition != "" {
		fmt.Fprintf(&b, "Composition direction for this image only: %q. Prefer this direction over general visual or method preferences within the confirmed product facts, reference, selected task, color and text constraints. ", recipe.Composition)
	}
	if recipe.TaskEvidence != "" {
		fmt.Fprintf(&b, "Additional confirmed information for this task (grounding only): %s. ", recipe.TaskEvidence)
	}
	if recipe.PromptVersion == galleryMarksPromptV1 {
		b.WriteString("Within this framing, preserve the original lettering, numbers, trademarks, logos, labels and patterns physically present on the reference product, exactly as seen and in place. " +
			"Do not erase, replace or translate them, and never guess or complete unclear marks or invent details. " +
			"Do not add text, symbols, patterns, captions, badges, advertising copy or background lettering. Never turn product data into overlays. ")
	} else if len(recipe.VisibleText) == 0 {
		b.WriteString("No visible text: no letters, numbers, headings, labels or symbols. ")
	} else {
		lines, _ := json.Marshal(recipe.VisibleText)
		fmt.Fprintf(&b, "Target text language: %s. The complete exclusive visible text list is %s. Render these exact literal strings once each in whitespace; do not translate, rewrite or add any other text. Brand names and units in this confirmed copy stay exact. ", recipe.Language, lines)
	}
	if hasTaskComposition {
		b.WriteString("Preserve confirmed product facts and obey the visible-text rules. This image's own composition direction, visual task and brief take priority over template defaults and method style guidance. Product facts and instructions are not visible copy. Output only the finished image.")
	} else {
		b.WriteString("These text and composition rules take priority over the visual direction and method guidance. Product facts and instructions are not visible copy. Output only the finished image.")
	}
	return b.String()
}

func writeImageTaskComposition(b *strings.Builder, brief string, recipe *ImageSlotRecipe) {
	fmt.Fprintf(b, "Visual task: %s. ", recipe.Purpose)
	if brief != "" {
		fmt.Fprintf(b, "Direction for this image: %s. ", brief)
	}
	var framing string
	switch recipe.Purpose {
	case "product_identity", "product_overview":
		framing = "Show the complete product with a clear outline and no distracting props."
	case "usage_scene", "use_scenario":
		framing = "Place the product in a credible setting for the product's known use. Keep environmental props distinct from the product and included items."
	case "detail_closeup", "detail_evidence":
		framing = "Fill the frame with a specific detail visible in the reference. Let the rest of the product fall outside the frame."
	}
	if framing != "" {
		fmt.Fprintf(b, "Task-specific framing when the direction leaves it open: %s ", framing)
	}
	fmt.Fprintf(b, "Template background default, only when this image's task and direction do not specify a background: %s. Target text language: %s. No table graphics, grids, document layouts, information panels or leader-line labels. ", recipe.Background, recipe.Language)
}

func validateReviewedImageText(set *ImageSetPlan, slot Slot, product *ProductContextRef) error {
	if set == nil {
		return nil
	}
	if set.Text == nil {
		return ErrValidation
	}
	if !set.Text.Valid(set.Source) || slot.Recipe == nil || slot.Recipe.Language != set.Text.Language || !slices.Equal(slot.Recipe.VisibleText, imageTextLines(set.Text, slot.ID)) {
		return ErrRevisionConflict
	}
	if !validImageSetPromptVersion(slot.Recipe.PromptVersion) ||
		(slot.Recipe.PromptVersion != ImageSetSchema && set.Target.Platform != "product") {
		return ErrValidation
	}
	key := agentconfig.RequiredTaskEvidence(slot.Recipe.Purpose)
	if key == "" && slot.Recipe.TaskEvidence != "" {
		return ErrRevisionConflict
	}
	if key != "" && (slot.Recipe.TaskEvidence == "" || slot.Recipe.EvidenceDigest != generationHash(struct {
		Source     ImageSourceBinding
		Key, Value string
	}{set.Source, key, slot.Recipe.TaskEvidence})) {
		return ErrRevisionConflict
	}
	if product != nil && slot.Recipe.Prompt != imageTextPrompt(*product, slot.Brief, slot.Recipe) {
		return ErrRevisionConflict
	}
	return nil
}

func CloneImageTextBinding(b *ImageTextBinding) *ImageTextBinding {
	if b == nil {
		return nil
	}
	copy := *b
	copy.TaskIDs = slices.Clone(b.TaskIDs)
	if b.Copy != nil {
		text := *b.Copy
		text.Lines = slices.Clone(b.Copy.Lines)
		copy.Copy = &text
	}
	return &copy
}
