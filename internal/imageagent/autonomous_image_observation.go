package imageagent

import (
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	strictjson "sigs.k8s.io/json"
)

const ProductImageObservationPlanVersion = aicapability.ProductImageObservationSchema

// This is the entire task material about what to observe. Desired values,
// output roles, and the generation brief stay in the frozen Workbench intent.
type ProductImageObservationInput struct {
	SourceIDs []string            `json:"sourceIds"`
	Fields    map[string][]string `json:"fields"`
}

func (b ProductImagePlanningBasis) ImageObservationInput() (ProductImageObservationInput, error) {
	if !b.Valid() {
		return ProductImageObservationInput{}, ErrValidation
	}
	input := ProductImageObservationInput{Fields: make(map[string][]string)}
	approved := false
	for _, goal := range b.Goals {
		if !validSuggestedImagePurpose(goal.Group, goal.Purpose) || len(goal.VisibleRequirements) == 0 ||
			goal.GenerationApproved && (approved || strings.TrimSpace(goal.Brief) == "") {
			return ProductImageObservationInput{}, ErrValidation
		}
		approved = approved || goal.GenerationApproved
		for field, criterion := range goal.VisibleRequirements {
			values := slices.Clone(criterion.Allowed)
			slices.Sort(values)
			if prior, exists := input.Fields[field]; exists && !slices.Equal(prior, values) {
				return ProductImageObservationInput{}, ErrValidation
			}
			input.Fields[field] = values
		}
	}
	if len(input.Fields) > 8 {
		return ProductImageObservationInput{}, ErrValidation
	}
	for _, original := range b.Originals {
		input.SourceIDs = append(input.SourceIDs, original.ID)
	}
	return input, nil
}

type productImageObservation struct {
	SourceID string            `json:"sourceId"`
	Observed map[string]string `json:"observed"`
}

func decodeProductImageObservationPlan(raw []byte, basis ProductImagePlanningBasis) (ProductImagePlan, error) {
	input, err := basis.ImageObservationInput()
	if err != nil {
		return ProductImagePlan{}, err
	}
	var response struct {
		Observations []productImageObservation `json:"observations"`
	}
	violations, err := strictjson.UnmarshalStrict(raw, &response, strictjson.DisallowDuplicateFields, strictjson.DisallowUnknownFields)
	if err != nil || len(violations) != 0 || len(response.Observations) != len(input.SourceIDs) {
		return ProductImagePlan{}, ErrValidation
	}
	for i, observation := range response.Observations {
		if observation.SourceID != input.SourceIDs[i] || len(observation.Observed) != len(input.Fields) {
			return ProductImagePlan{}, ErrValidation
		}
		for field, values := range input.Fields {
			value := observation.Observed[field]
			if value != "unknown" && !slices.Contains(values, value) {
				return ProductImagePlan{}, ErrValidation
			}
		}
	}

	plan := ProductImagePlan{Version: ProductImageObservationPlanVersion}
	used := make(map[string]bool)
	for _, goal := range basis.Goals {
		slot := PlannedImageSlot{GoalID: goal.ID, Group: goal.Group, Purpose: goal.Purpose, Action: "check", Reason: "现有图片还不能确认符合这个图位要求。"}
		var mismatches []PlanningCoverage
		unknown := make(map[string]bool)
		applicable := 0
		for i, observation := range response.Observations {
			if variant := basis.Originals[i].VariantID; variant != "" && variant != goal.VariantID {
				continue
			}
			applicable++
			evidence := PlanningCoverage{SourceID: observation.SourceID, Observed: make(map[string]string, len(goal.VisibleRequirements))}
			for field := range goal.VisibleRequirements {
				evidence.Observed[field] = observation.Observed[field]
			}
			if !used[observation.SourceID] && evidence.supportsGoal(goal.VisibleRequirements, false) {
				evidence.Fit = "reuse"
				slot.Action, slot.SourceID = "reuse", observation.SourceID
				slot.Coverage = []PlanningCoverage{evidence}
				slot.Reason = "原图符合这个图位的可见要求。"
				used[slot.SourceID] = true
				break
			}
			if evidence.supportsGoal(goal.VisibleRequirements, true) {
				evidence.Fit = "unsuitable"
				mismatches = append(mismatches, evidence)
				continue
			}
			for field, value := range evidence.Observed {
				if value == "unknown" {
					unknown[field] = true
				}
			}
		}
		// This is source evidence, independent of authority to create a new image.
		slot.ConfirmedGap = slot.Action == "check" && applicable > 0 && len(mismatches) == applicable
		if slot.ConfirmedGap && goal.GenerationApproved {
			var refs []string
			for _, evidence := range mismatches {
				if used[evidence.SourceID] && len(refs) < 3 {
					refs = append(refs, evidence.SourceID)
				}
			}
			if len(refs) > 0 {
				slot.Action, slot.Reason, slot.Composition = "generate", "", goal.Brief
				slot.Coverage, slot.References = mismatches, refs
			}
		}
		if slot.Action == "check" {
			slot.Reason = unconfirmedOriginalReason(unknown)
		}
		plan.Slots = append(plan.Slots, slot)
	}
	return plan, nil
}

// These are display labels for the trial's existing structured evidence
// fields; neither eligibility nor dispatch depends on wording.
func unconfirmedOriginalReason(unknown map[string]bool) string {
	labels := []struct{ field, label string }{
		{"camera-angle", "拍摄角度"},
		{"setting", "拍摄场景"},
		{"dimension-labels", "是否带尺寸标注"},
		{"joint-insets", "是否有连接处特写"},
		{"shoes-on-rack", "鞋架是否空置"},
	}
	var details []string
	for _, item := range labels {
		if unknown[item.field] {
			details = append(details, item.label)
		}
	}
	if len(details) != 0 {
		return "无法确认原图中" + strings.Join(details, "、") + "。"
	}
	return "现有图片还不能确认符合这个图位要求。"
}
