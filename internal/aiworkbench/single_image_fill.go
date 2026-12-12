package aiworkbench

import (
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

var (
	ErrSingleFillCount = errors.New("image plan did not confirm one missing image and all other originals")
	ErrSingleFillScene = errors.New("image plan does not match the authorized scene")
)

// CheckAuthorizedSingleFill checks the generation scope independently of
// receipt validity. A valid vision receipt can still be outside that scope.
func (i ImageTaskIntent) CheckAuthorizedSingleFill(plan imageagent.ProductImagePlan) error {
	consent := i.Input.Consent
	if consent == nil || !consent.SingleFill {
		return nil
	}
	if i.Autonomous == nil {
		return ErrSingleFillScene
	}
	missing := plan.GenerationSlots()
	if len(missing) != 1 {
		return ErrSingleFillCount
	}
	for _, slot := range plan.Slots {
		if slot.Action != "generate" && slot.Action != "reuse" && slot.Action != "pad" {
			return ErrSingleFillCount
		}
	}
	slot := missing[0]
	purpose := slot.Purpose
	for _, goal := range i.Autonomous.Goals {
		if goal.ID != slot.GoalID {
			continue
		}
		if goal.Brief != "" && goal.Brief != consent.Brief {
			return ErrSingleFillScene
		}
		if !goal.Flexible() {
			purpose = goal.Purpose
		}
		break
	}
	if slot.Composition != consent.Brief || (purpose != "usage_scene" && purpose != "use_scenario") {
		return ErrSingleFillScene
	}
	return nil
}
