package imageagent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	strictjson "sigs.k8s.io/json"
)

const (
	MaxProductImagePlanBytes        = 16 << 10
	ProductImageEvidencePlanVersion = aicapability.ProductImageEvidenceSchemaVersion
	maxImageEvidenceReasonBytes     = 512
)

type ProductImageGoal struct {
	ID                  string                             `json:"id"`
	Group               string                             `json:"group"`
	Purpose             string                             `json:"purpose"`
	Brief               string                             `json:"brief,omitempty"`
	VariantID           string                             `json:"variantId,omitempty"`
	VisibleRequirements map[string]ImageVisibleRequirement `json:"visibleRequirements,omitempty"`
	GenerationApproved  bool                               `json:"generationApproved,omitempty"`
}

func (g ProductImageGoal) Flexible() bool { return g.Group == "" && g.Purpose == "" }

// FlexibleImageGoals freeze the requested count and order. The planner can
// propose distinct existing purposes for these slots based on the brief.
func FlexibleImageGoals(count int) []ProductImageGoal {
	if count < 1 || count > asset.ImageDeliveryBatchMaxFiles {
		return nil
	}
	goals := make([]ProductImageGoal, count)
	for i := range goals {
		goals[i].ID = fmt.Sprintf("image-%d", i+1)
	}
	return goals
}

type PlanningOriginal struct {
	ID        string `json:"id"`
	VariantID string `json:"variantId,omitempty"`
}

// The product/source owner supplies these identifiers. The planner can only
// return references to them and cannot add product facts or image URLs.
type ProductImagePlanningBasis struct {
	Goals     []ProductImageGoal `json:"goals"`
	Originals []PlanningOriginal `json:"originals"`
}

type ImageVisibleRequirement struct {
	Expected string   `json:"expected"`
	Allowed  []string `json:"allowed"`
}

type PlanningCoverage struct {
	SourceID string            `json:"sourceId"`
	Fit      string            `json:"fit"`
	Observed map[string]string `json:"observed,omitempty"`
}

type PlannedImageSlot struct {
	ConfirmedGap bool               `json:"-"`
	GoalID       string             `json:"goalId"`
	Group        string             `json:"group,omitempty"`
	Purpose      string             `json:"purpose,omitempty"`
	Action       string             `json:"action"`
	SourceID     string             `json:"sourceId,omitempty"`
	References   []string           `json:"references,omitempty"`
	Coverage     []PlanningCoverage `json:"coverage,omitempty"`
	Composition  string             `json:"composition,omitempty"`
	Reason       string             `json:"reason,omitempty"`
}

func (p ProductImagePlan) ResolvedGoals(basis ProductImagePlanningBasis) []ProductImageGoal {
	goals := append([]ProductImageGoal(nil), basis.Goals...)
	for i := range goals {
		if goals[i].Flexible() {
			goals[i].Group, goals[i].Purpose = p.Slots[i].Group, p.Slots[i].Purpose
		}
	}
	return goals
}

// DerivedParameters creates a neutral, no-text configuration for missing
// slots from a validated flexible plan. The original plan stays the authority.
func (p ProductImagePlan) DerivedParameters(planDigest string) (agentconfig.DerivedImageParameters, string, error) {
	params := agentconfig.SetTemplate{Schema: agentconfig.ImageConfigurationSchema, Mode: "standard", Language: "en",
		Background: "Keep the original product colors and use a neutral background appropriate to the approved image purpose."}
	for _, slot := range p.GenerationSlots() {
		if !validSuggestedImagePurpose(slot.Group, slot.Purpose) {
			return agentconfig.DerivedImageParameters{}, "", ErrValidation
		}
		task := agentconfig.ContentTask{ID: slot.GoalID, Purpose: slot.Purpose}
		if slot.Group == "carousel" {
			params.Carousel = append(params.Carousel, task)
		} else {
			params.Detail = append(params.Detail, task)
		}
	}
	derived := agentconfig.DerivedImageParameters{Version: agentconfig.ProductImageDerivedParametersVersion, PlanDigest: planDigest, Parameters: params}
	if !derived.Valid() {
		return agentconfig.DerivedImageParameters{}, "", ErrValidation
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return agentconfig.DerivedImageParameters{}, "", err
	}
	digest := sha256.Sum256(raw)
	return derived, hex.EncodeToString(digest[:]), nil
}

type ProductImagePlan struct {
	Version string             `json:"version"`
	Slots   []PlannedImageSlot `json:"slots"`
}

// ValidAuthorizedImageScene checks the format consumed by the image generator.
func ValidAuthorizedImageScene(value string) bool {
	return value != "" && value == strings.TrimSpace(value) && validImageComposition(value)
}

func (p ProductImagePlan) GenerationSlots() []PlannedImageSlot {
	out := make([]PlannedImageSlot, 0, len(p.Slots))
	for _, slot := range p.Slots {
		if slot.Action == "generate" {
			out = append(out, slot)
		}
	}
	return out
}

func DecodeProductImagePlan(raw []byte, basis ProductImagePlanningBasis) (ProductImagePlan, error) {
	return DecodeProductImagePlanForVersion(raw, basis, aicapability.ProductImagePlanningSchemaVersion)
}

// DecodeProductImagePlanForVersion checks the expected schema from the authorized
// route, never a schema selected by the model's response.
func DecodeProductImagePlanForVersion(raw []byte, basis ProductImagePlanningBasis, expectedVersion string) (ProductImagePlan, error) {
	if expectedVersion == ProductImageObservationPlanVersion {
		if len(raw) == 0 || len(raw) > MaxProductImagePlanBytes {
			return ProductImagePlan{}, ErrValidation
		}
		return decodeProductImageObservationPlan(raw, basis)
	}
	requireFitEvidence := expectedVersion == ProductImageEvidencePlanVersion
	if !requireFitEvidence && expectedVersion != aicapability.ProductImagePlanningSchemaVersion {
		return ProductImagePlan{}, ErrValidation
	}
	var plan ProductImagePlan
	if len(raw) == 0 || len(raw) > MaxProductImagePlanBytes || !basis.Valid() {
		return plan, ErrValidation
	}
	violations, err := strictjson.UnmarshalStrict(raw, &plan, strictjson.DisallowDuplicateFields, strictjson.DisallowUnknownFields)
	if err != nil || len(violations) != 0 || plan.Version != expectedVersion || len(plan.Slots) != len(basis.Goals) ||
		(!requireFitEvidence && hasCoverageObservationField(raw)) {
		return ProductImagePlan{}, ErrValidation
	}
	used := make(map[string]bool, len(plan.Slots))
	observations := make(map[[2]string]string)
	purposes := make(map[[2]string]bool, len(plan.Slots))
	detail := false
	for index, slot := range plan.Slots {
		goal := basis.Goals[index]
		if slot.GoalID != goal.ID || !slot.valid(basis.Originals, goal, requireFitEvidence) {
			return ProductImagePlan{}, fmt.Errorf("%w: invalid proposal for image %d", ErrValidation, index+1)
		}
		for _, coverage := range slot.Coverage {
			for field, observed := range coverage.Observed {
				key := [2]string{coverage.SourceID, field}
				if prior, exists := observations[key]; exists && prior != observed {
					return ProductImagePlan{}, fmt.Errorf("%w: conflicting observations for image %d", ErrValidation, index+1)
				}
				observations[key] = observed
			}
		}
		if slot.SourceID != "" && used[slot.SourceID] {
			return ProductImagePlan{}, fmt.Errorf("%w: repeated delivery source", ErrValidation)
		}
		if goal.Flexible() && slot.Action != "check" {
			key := [2]string{slot.Group, slot.Purpose}
			if !validSuggestedImagePurpose(slot.Group, slot.Purpose) || purposes[key] || (detail && slot.Group == "carousel") {
				return ProductImagePlan{}, fmt.Errorf("%w: invalid proposed purpose for image %d", ErrValidation, index+1)
			}
			purposes[key] = true
			detail = slot.Group == "detail"
		} else if slot.Group != "" || slot.Purpose != "" {
			return ProductImagePlan{}, ErrValidation
		}
		used[slot.SourceID] = true
	}
	return plan, nil
}

// Preserve the strict v1 shape even when a newer field is explicitly set
// to null or to an empty object.
func hasCoverageObservationField(raw []byte) bool {
	var wire struct {
		Slots []struct {
			Coverage []map[string]json.RawMessage `json:"coverage"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return true
	}
	for _, slot := range wire.Slots {
		for _, coverage := range slot.Coverage {
			if _, present := coverage["observed"]; present {
				return true
			}
		}
	}
	return false
}

func validSuggestedImagePurpose(group, purpose string) bool {
	return slices.Contains(SuggestedImagePurposes(group), purpose)
}

// SuggestedImagePurposes lists existing purposes that only need the visible
// original images. Purposes that require other facts stay in the check path.
func SuggestedImagePurposes(group string) []string {
	var allowed []agentconfig.ContentTaskDefinition
	switch group {
	case "carousel":
		allowed = agentconfig.CarouselContentTasks()
	case "detail":
		allowed = agentconfig.DetailContentTasks()
	}
	purposes := make([]string, 0, len(allowed))
	for _, task := range allowed {
		if task.Evidence == "" {
			purposes = append(purposes, task.Purpose)
		}
	}
	return purposes
}

func (b ProductImagePlanningBasis) Valid() bool {
	if len(b.Goals) == 0 || len(b.Goals) > asset.ImageDeliveryBatchMaxFiles || len(b.Originals) == 0 || len(b.Originals) > aicapability.MaximumProductPlanningImages {
		return false
	}
	goalIDs := make(map[string]bool, len(b.Goals))
	flexible := b.Goals[0].Flexible()
	for _, goal := range b.Goals {
		if !agent.ValidID(goal.ID) || goalIDs[goal.ID] || goal.Flexible() != flexible ||
			(!flexible && (goal.Group != "carousel" && goal.Group != "detail" || !agent.ValidID(goal.Purpose))) ||
			!agentconfig.ValidSetText(goal.Brief, agentconfig.MaxSetBriefBytes) ||
			(goal.VariantID != "" && !agent.ValidID(goal.VariantID)) || !validVisibleRequirements(goal.VisibleRequirements) {
			return false
		}
		goalIDs[goal.ID] = true
	}
	originalIDs := make(map[string]bool, len(b.Originals))
	for _, item := range b.Originals {
		if !agent.ValidID(item.ID) || originalIDs[item.ID] || (item.VariantID != "" && !agent.ValidID(item.VariantID)) {
			return false
		}
		originalIDs[item.ID] = true
	}
	return true
}

func validVisibleRequirements(requirements map[string]ImageVisibleRequirement) bool {
	if len(requirements) > 8 {
		return false
	}
	for field, criterion := range requirements {
		if !agent.ValidID(field) || len(criterion.Allowed) > 12 || !slices.Contains(criterion.Allowed, criterion.Expected) {
			return false
		}
		seen := make(map[string]bool, len(criterion.Allowed))
		for _, value := range criterion.Allowed {
			if !agent.ValidID(value) || value == "unknown" || seen[value] {
				return false
			}
			seen[value] = true
		}
	}
	return true
}

func (slot PlannedImageSlot) valid(originals []PlanningOriginal, goal ProductImageGoal, requireFitEvidence bool) bool {
	if goal.GenerationApproved || !requireFitEvidence && len(goal.VisibleRequirements) != 0 {
		return false
	}
	allowed := make(map[string]bool, len(originals))
	for _, original := range originals {
		if original.VariantID == "" || original.VariantID == goal.VariantID {
			allowed[original.ID] = true
		}
	}
	switch slot.Action {
	case "reuse", "pad":
		if !allowed[slot.SourceID] || len(slot.References) != 0 || slot.Composition != "" {
			return false
		}
		if !requireFitEvidence {
			return len(slot.Coverage) == 0 && slot.Reason == ""
		}
		return len(slot.Coverage) == 1 && slot.Coverage[0].SourceID == slot.SourceID && slot.Coverage[0].Fit == slot.Action && slot.Coverage[0].supportsGoal(goal.VisibleRequirements, false) &&
			strings.TrimSpace(slot.Reason) != "" && agentconfig.ValidSetText(slot.Reason, maxImageEvidenceReasonBytes)
	case "check":
		return slot.SourceID == "" && len(slot.References) == 0 && len(slot.Coverage) == 0 && slot.Composition == "" &&
			strings.TrimSpace(slot.Reason) != "" && agentconfig.ValidSetText(slot.Reason, maxImageEvidenceReasonBytes)
	case "generate":
		return slot.SourceID == "" && slot.Reason == "" && strings.TrimSpace(slot.Composition) != "" &&
			agentconfig.ValidSetText(slot.Composition, agentconfig.MaxSetBriefBytes) && completeMissingEvidence(allowed, slot.Coverage, slot.References, goal.VisibleRequirements)
	default:
		return false
	}
}

// A definite mismatch is sufficient to exclude an original. An unknown
// value alone cannot establish a missing picture.
func (c PlanningCoverage) supportsGoal(requirements map[string]ImageVisibleRequirement, requireMismatch bool) bool {
	if len(c.Observed) != len(requirements) {
		return false
	}
	mismatch, uncertain := false, false
	for field, criterion := range requirements {
		value := c.Observed[field]
		if value == "unknown" {
			uncertain = true
			continue
		}
		if !slices.Contains(criterion.Allowed, value) {
			return false
		}
		mismatch = mismatch || value != criterion.Expected
	}
	if requireMismatch {
		return len(requirements) == 0 || mismatch
	}
	return !mismatch && !uncertain
}

func completeMissingEvidence(allowed map[string]bool, coverage []PlanningCoverage, refs []string, requirements map[string]ImageVisibleRequirement) bool {
	if len(coverage) != len(allowed) || len(refs) == 0 || len(refs) > agentconfig.MaxSetSourceReferences {
		return false
	}
	covered := make(map[string]bool, len(coverage))
	for _, item := range coverage {
		if !allowed[item.SourceID] || covered[item.SourceID] || item.Fit != "unsuitable" || !item.supportsGoal(requirements, true) {
			return false
		}
		covered[item.SourceID] = true
	}
	seen := make(map[string]bool, len(refs))
	for _, id := range refs {
		if !allowed[id] || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
