package aiworkbench

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
)

func TestAuthorizedSingleFillRequiresAnExactSceneAndOnlyOneMissingImage(t *testing.T) {
	const scene = "Show the lamp switched on beside a book."
	for _, tc := range []struct {
		name         string
		secondAction string
		purpose      string
		composition  string
		goal         []imageagent.ProductImageGoal
		want         error
	}{
		{"approved scene", "reuse", "use_scenario", scene, nil, nil},
		{"different scene", "reuse", "use_scenario", "Show the lamp in a storefront.", nil, ErrSingleFillScene},
		{"unapproved wording", "reuse", "use_scenario", scene + " Change its color.", nil, ErrSingleFillScene},
		{"different purpose", "reuse", "detail_closeup", scene, nil, ErrSingleFillScene},
		{"two proposed images", "generate", "use_scenario", scene, nil, ErrSingleFillCount},
		{"uncertain remaining slot", "check", "use_scenario", scene, nil, ErrSingleFillCount},
		{"template scene", "pad", "", scene, []imageagent.ProductImageGoal{{ID: "first", Purpose: "usage_scene"}}, nil},
		{"conflicting template direction", "reuse", "", scene, []imageagent.ProductImageGoal{{ID: "first", Purpose: "usage_scene", Brief: "Show the lamp switched off."}}, ErrSingleFillScene},
	} {
		t.Run(tc.name, func(t *testing.T) {
			intent := ImageTaskIntent{
				Input:      ImageTaskInput{Consent: &AutonomousImageConsent{UseAvailablePoints: true, SingleFill: true, Brief: scene}},
				Autonomous: &AutonomousImageExecution{Goals: tc.goal},
			}
			plan := imageagent.ProductImagePlan{Slots: []imageagent.PlannedImageSlot{
				{GoalID: "first", Action: "generate", Purpose: tc.purpose, Composition: tc.composition},
				{GoalID: "second", Action: tc.secondAction},
			}}
			require.ErrorIs(t, intent.CheckAuthorizedSingleFill(plan), tc.want)
		})
	}
}

func TestSingleFillConsentRequiresAGeneratorSafeScene(t *testing.T) {
	consent := AutonomousImageConsent{UseAvailablePoints: true, SingleFill: true}
	for _, scene := range []string{"", " ", " Leading space", "First line\nsecond line", "Tab\tinside"} {
		consent.Brief = scene
		require.False(t, consent.Valid())
	}
	consent.Brief = "Show the tray on a shelf."
	require.True(t, consent.Valid())
	consent.ReusePriorPlanning = true
	require.False(t, consent.Valid())
}
