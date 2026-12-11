package aicapability

import (
	"encoding/json"
	"slices"
)

// ProductImageEvidenceSchema binds the existing v2 plan to the original source
// order and goal evidence allowed by this specific task.
func ProductImageEvidenceSchema(promptJSON string, imageCount int) ([]string, map[string]any, bool) {
	var prompt struct {
		Basis struct {
			Originals []struct{ ID string } `json:"originals"`
			Goals     []struct {
				ID                  string
				VisibleRequirements map[string]struct{ Allowed []string } `json:"visibleRequirements"`
			} `json:"goals"`
		} `json:"basis"`
	}
	if err := json.Unmarshal([]byte(promptJSON), &prompt); err != nil ||
		len(prompt.Basis.Originals) != imageCount || len(prompt.Basis.Goals) == 0 {
		return nil, nil, false
	}
	sources := make([]string, 0, len(prompt.Basis.Originals))
	for _, original := range prompt.Basis.Originals {
		if original.ID == "" || slices.Contains(sources, original.ID) {
			return nil, nil, false
		}
		sources = append(sources, original.ID)
	}
	goals := make([]string, 0, len(prompt.Basis.Goals))
	observedValues := make(map[string][]string)
	for _, goal := range prompt.Basis.Goals {
		if goal.ID == "" || slices.Contains(goals, goal.ID) {
			return nil, nil, false
		}
		goals = append(goals, goal.ID)
		for name, requirement := range goal.VisibleRequirements {
			values := append(observedValues[name], "unknown")
			values = append(values, requirement.Allowed...)
			slices.Sort(values)
			observedValues[name] = slices.Compact(values)
		}
	}
	observed := make(map[string]any, len(observedValues))
	for name, values := range observedValues {
		observed[name] = evidenceStringSchema(values...)
	}
	source := evidenceStringSchema(sources...)
	fields := map[string]any{"sourceId": source, "fit": evidenceStringSchema("reuse", "pad", "unsuitable")}
	if len(observed) != 0 {
		fields["observed"] = evidenceObjectSchema(observed)
	}
	coverage := evidenceObjectSchema(fields, "sourceId", "fit")
	slot := evidenceObjectSchema(map[string]any{
		"goalId": evidenceStringSchema(goals...), "action": evidenceStringSchema("reuse", "pad", "check", "generate"),
		"group": evidenceStringSchema("carousel", "detail"), "purpose": evidenceStringSchema(),
		"sourceId": source, "references": map[string]any{"type": "array", "items": source},
		"coverage":    map[string]any{"type": "array", "items": coverage},
		"composition": evidenceStringSchema(), "reason": evidenceStringSchema(),
	}, "goalId", "action")
	return sources, evidenceObjectSchema(map[string]any{
		"version": evidenceStringSchema(ProductImageEvidenceSchemaVersion),
		"slots":   map[string]any{"type": "array", "items": slot, "minItems": len(goals), "maxItems": len(goals)},
	}, "version", "slots"), true
}

// BailianProductVisionOutputFormat returns the same bounded request field for
// quoting and for the pinned Chat Completions transport.
func BailianProductVisionOutputFormat(prompt string, count int) ([]string, json.RawMessage, bool) {
	sources, schema, ok := ProductImageEvidenceSchema(prompt, count)
	if !ok {
		return nil, nil, false
	}
	format, err := json.Marshal(map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name": "product_image_plan_v2", "strict": true, "schema": schema,
		},
	})
	return sources, format, err == nil && len(format) <= MaximumBailianPlanningFormatBytes
}

func evidenceStringSchema(values ...string) map[string]any {
	schema := map[string]any{"type": "string"}
	if len(values) != 0 {
		schema["enum"] = values
	}
	return schema
}

func evidenceObjectSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
	if len(required) != 0 {
		schema["required"] = required
	}
	return schema
}
