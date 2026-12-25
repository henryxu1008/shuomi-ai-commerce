package goalresult

import (
	"strings"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

// DisplayText renders provenance from the actual tool owner, not names or
// prices fabricated in reply text. Call only after fresh disclosure checks.
// Never return partial text on a missing reference or projection failure.
func DisplayText(record agent.Record, describe func(agent.Observation, string) (string, error)) (string, error) {
	result, ok := FromRecord(record)
	if !ok || result.Preparation != nil {
		return "", agent.ErrInvalid
	}
	return displayResult(result, record.State.History, describe, record.State.RunID)
}

func displayResult(result Result, historyRows []agent.Observation, describe func(agent.Observation, string) (string, error), runID string) (string, error) {
	if len(result.Sources) == 0 {
		for _, o := range historyRows {
			if o.Tool.ID != "" {
				return "", agent.ErrInvalid
			}
		}
		return result.Text, nil
	}
	if describe == nil {
		return "", agent.ErrInvalid
	}
	history := map[string]agent.Observation{}
	for _, o := range historyRows {
		if o.Tool.ID != "" {
			if _, dup := history[o.CallID]; dup {
				return "", agent.ErrInvalid
			}
			history[o.CallID] = o
		}
	}
	var b strings.Builder
	b.WriteString(result.Text)
	b.WriteString("\n\n资料出处：")
	for _, src := range result.Sources {
		o, exists := history[src.CallID]
		if !exists || runID != "" && o.CallID != agent.StepCallID(runID, o.Step) || !src.ValidRefs(false, true) {
			return "", agent.ErrInvalid
		}
		refs := src.Refs
		if len(refs) == 0 {
			refs = []string{""}
		}
		for _, r := range refs {
			label, err := describe(o, r)
			if err != nil {
				return "", err
			}
			if label == "" || len(label) > 1200 || !utf8.ValidString(label) || strings.ContainsAny(label, "\r\n\x00") || b.Len()+len("\n• ")+len(label) > MaxReplyTextBytes {
				return "", agent.ErrInvalid
			}
			b.WriteString("\n• ")
			b.WriteString(label)
		}
	}
	return b.String(), nil
}
