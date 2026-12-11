package imageagent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestProductImagePlanUsesLastOriginalAndGeneratesOnlyMissingSlot(t *testing.T) {
	for _, count := range []int{2, 5} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			basis, plan := visualPlanFixture(t, count)
			raw, err := json.Marshal(plan)
			require.NoError(t, err)
			got, err := DecodeProductImagePlan(raw, basis)
			require.NoError(t, err)
			require.Len(t, got.Slots, count)
			require.Equal(t, "original-7", got.Slots[0].SourceID)
			require.Equal(t, []PlannedImageSlot{plan.Slots[count-1]}, got.GenerationSlots())
		})
	}
}

func TestProductImagePlanDoesNotGenerateWhenOriginalsFitOrEvidenceIsUnclear(t *testing.T) {
	for _, last := range []PlannedImageSlot{
		{GoalID: "goal-2", Action: "pad", SourceID: "original-6"},
		{GoalID: "goal-2", Action: "check", Reason: "原图看不清商品的连接方式"},
	} {
		t.Run(last.Action, func(t *testing.T) {
			basis, plan := visualPlanFixture(t, 2)
			plan.Slots[1] = last
			raw, err := json.Marshal(plan)
			require.NoError(t, err)
			got, err := DecodeProductImagePlan(raw, basis)
			require.NoError(t, err)
			require.Empty(t, got.GenerationSlots())
		})
	}
}

func TestProductImagePlanBlocksUnsafeGenerationAdvice(t *testing.T) {
	for name, change := range map[string]func(*ProductImagePlanningBasis, *ProductImagePlan){
		"last original omitted": func(_ *ProductImagePlanningBasis, p *ProductImagePlan) {
			p.Slots[1].Coverage = p.Slots[1].Coverage[:6]
		},
		"unsettled evidence": func(_ *ProductImagePlanningBasis, p *ProductImagePlan) {
			p.Slots[1].Coverage[6].Fit = "uncertain"
		},
		"suitable image already exists": func(_ *ProductImagePlanningBasis, p *ProductImagePlan) {
			p.Slots[1].Coverage[6].Fit = "reuse"
		},
		"out-of-scope reference": func(_ *ProductImagePlanningBasis, p *ProductImagePlan) {
			p.Slots[1].References[0] = "other-product"
		},
		"duplicate reference": func(_ *ProductImagePlanningBasis, p *ProductImagePlan) {
			p.Slots[1].References[1] = p.Slots[1].References[0]
		},
		"wrong group": func(b *ProductImagePlanningBasis, _ *ProductImagePlan) {
			b.Originals[1].VariantID = "red-only"
		},
		"unexpected slot": func(_ *ProductImagePlanningBasis, p *ProductImagePlan) {
			p.Slots[1].GoalID = "new-slot"
		},
	} {
		t.Run(name, func(t *testing.T) {
			basis, plan := visualPlanFixture(t, 2)
			change(&basis, &plan)
			raw, err := json.Marshal(plan)
			require.NoError(t, err)
			_, err = DecodeProductImagePlan(raw, basis)
			require.ErrorIs(t, err, ErrValidation)
		})
	}
}

func visualPlanFixture(t *testing.T, count int) (ProductImagePlanningBasis, ProductImagePlan) {
	t.Helper()
	var basis ProductImagePlanningBasis
	p := ProductImagePlan{Version: aicapability.ProductImagePlanningSchemaVersion}
	for i := 1; i <= 7; i++ {
		basis.Originals = append(basis.Originals, PlanningOriginal{ID: fmt.Sprintf("original-%d", i)})
	}
	for i := 1; i <= count; i++ {
		goal := fmt.Sprintf("goal-%d", i)
		basis.Goals = append(basis.Goals, ProductImageGoal{ID: goal, Purpose: "structure", Group: "detail"})
		p.Slots = append(p.Slots, PlannedImageSlot{GoalID: goal, Action: "reuse", SourceID: fmt.Sprintf("original-%d", 8-i)})
	}
	gap := &p.Slots[count-1]
	gap.Action, gap.SourceID = "generate", ""
	gap.References = []string{"original-2", "original-7"}
	gap.Composition = "Show the complete assembly and visible fasteners against the approved backdrop."
	for _, original := range basis.Originals {
		gap.Coverage = append(gap.Coverage, PlanningCoverage{SourceID: original.ID, Fit: "unsuitable"})
	}
	return basis, p
}

func TestProductImageEvidencePlan(t *testing.T) {
	for _, tt := range []struct {
		name         string
		action       string
		omitEvidence bool
		otherSource  bool
		wrongFit     bool
		generated    int
		valid        bool
	}{
		{name: "enough originals", action: "reuse", valid: true},
		{name: "only framing needs work", action: "pad", valid: true},
		{name: "one missing image", action: "generate", generated: 1, valid: true},
		{name: "uncertain fit", action: "check", valid: true},
		{name: "original response picked an unrelated source", action: "pad", omitEvidence: true},
		{name: "evidence refers to another source", action: "pad", otherSource: true},
		{name: "framing contradicts visible evidence", action: "pad", wrongFit: true},
		{name: "reuse without evidence", action: "reuse", omitEvidence: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			basis, plan := visualPlanFixture(t, 4)
			plan.Version = ProductImageEvidencePlanVersion
			for i := range plan.Slots[:3] {
				slot := &plan.Slots[i]
				slot.Coverage = []PlanningCoverage{{SourceID: slot.SourceID, Fit: "reuse"}}
				slot.Reason = "The original shows the complete requested view."
			}
			if tt.action != "generate" {
				slot := PlannedImageSlot{GoalID: "goal-4", Action: tt.action}
				if tt.action == "check" {
					slot.Reason = "The original does not show whether the rear joint matches."
				} else {
					slot.SourceID = "original-3"
					if !tt.omitEvidence {
						fit, evidenceSource := tt.action, slot.SourceID
						if tt.otherSource {
							evidenceSource = "original-1"
						}
						if tt.wrongFit {
							fit = "unsuitable"
						}
						slot.Coverage = []PlanningCoverage{{SourceID: evidenceSource, Fit: fit}}
						slot.Reason = "The requested assembly is visible, and only the canvas needs extending."
					}
				}
				plan.Slots[3] = slot
			}

			raw, err := json.Marshal(plan)
			require.NoError(t, err)
			got, err := DecodeProductImagePlanForVersion(raw, basis, ProductImageEvidencePlanVersion)
			if !tt.valid {
				require.ErrorIs(t, err, ErrValidation)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "original-7", got.Slots[0].SourceID)
			require.Len(t, got.GenerationSlots(), tt.generated)
		})
	}
}

func TestProductImagePlanRejectsVersionDowngrade(t *testing.T) {
	basis, oldPlan := visualPlanFixture(t, 2)
	raw, err := json.Marshal(oldPlan)
	require.NoError(t, err)
	_, err = DecodeProductImagePlanForVersion(raw, basis, ProductImageEvidencePlanVersion)
	require.ErrorIs(t, err, ErrValidation)
	_, err = DecodeProductImagePlan(raw, basis)
	require.NoError(t, err)
}

func TestImagePlanChecksFrozenVisibleRequirements(t *testing.T) {
	for _, tt := range []struct {
		name   string
		action string
		shape  string
		color  string
		valid  bool
	}{
		{name: "visible required subject", action: "reuse", shape: "star", color: "purple", valid: true},
		{name: "visually different source cannot claim reuse", action: "reuse", shape: "diamond", color: "yellow"},
		{name: "visually different source cannot claim pad", action: "pad", shape: "diamond", color: "yellow"},
		{name: "unknown match cannot claim replacement", action: "generate", shape: "unknown", color: "purple"},
		{name: "known mismatch excludes the original", action: "generate", shape: "diamond", color: "yellow", valid: true},
		{name: "unrecognized attribute value", action: "generate", shape: "polygon", color: "yellow"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			basis, plan := visualPlanFixture(t, 1)
			plan.Version = ProductImageEvidencePlanVersion
			basis.Originals = basis.Originals[:1]
			basis.Goals[0].VisibleRequirements = map[string]ImageVisibleRequirement{
				"shape": {Expected: "star", Allowed: []string{"star", "diamond"}},
				"color": {Expected: "purple", Allowed: []string{"purple", "yellow"}},
			}
			coverage := PlanningCoverage{SourceID: "original-1", Fit: tt.action, Observed: map[string]string{"shape": tt.shape, "color": tt.color}}
			slot := PlannedImageSlot{GoalID: "goal-1", Action: tt.action}
			if tt.action == "generate" {
				coverage.Fit = "unsuitable"
				slot.References = []string{"original-1"}
				slot.Composition = "Create the missing approved view."
			} else {
				slot.SourceID = "original-1"
				slot.Reason = "The source shows its foreground object."
			}
			slot.Coverage = []PlanningCoverage{coverage}
			plan.Slots[0] = slot
			raw, err := json.Marshal(plan)
			require.NoError(t, err)
			got, err := DecodeProductImagePlanForVersion(raw, basis, ProductImageEvidencePlanVersion)
			if !tt.valid {
				require.ErrorIs(t, err, ErrValidation)
				return
			}
			require.NoError(t, err)
			require.Len(t, got.Slots, 1)
		})
	}
}

func TestEvidencePlanRejectsConflictingObservationsForOneOriginal(t *testing.T) {
	basis, plan := visualPlanFixture(t, 2)
	plan.Version = ProductImageEvidencePlanVersion
	basis.Originals = []PlanningOriginal{{ID: "original-7"}}
	for i := range basis.Goals {
		basis.Goals[i].VisibleRequirements = map[string]ImageVisibleRequirement{
			"color": {Expected: "purple", Allowed: []string{"purple", "yellow"}},
		}
	}
	plan.Slots[0].Reason = "The observed original is purple."
	plan.Slots[0].Coverage = []PlanningCoverage{{SourceID: "original-7", Fit: "reuse", Observed: map[string]string{"color": "purple"}}}
	plan.Slots[1].Coverage = []PlanningCoverage{{SourceID: "original-7", Fit: "unsuitable", Observed: map[string]string{"color": "yellow"}}}
	plan.Slots[1].References = []string{"original-7"}
	raw, err := json.Marshal(plan)
	require.NoError(t, err)
	_, err = DecodeProductImagePlanForVersion(raw, basis, ProductImageEvidencePlanVersion)
	require.ErrorIs(t, err, ErrValidation)
}

func TestLegacyImagePlanRejectsObservationField(t *testing.T) {
	basis, plan := visualPlanFixture(t, 1)
	for _, value := range []string{"{}", "null"} {
		raw, err := json.Marshal(plan)
		require.NoError(t, err)
		changed := strings.Replace(string(raw), "\"fit\":\"unsuitable\"", "\"fit\":\"unsuitable\",\"observed\":"+value, 1)
		_, err = DecodeProductImagePlan([]byte(changed), basis)
		require.ErrorIs(t, err, ErrValidation)
	}
}
