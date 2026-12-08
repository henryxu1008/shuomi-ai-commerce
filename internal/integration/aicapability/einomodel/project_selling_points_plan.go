package einomodel

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	strict "sigs.k8s.io/json"
)

const maxProjectSellingPointsPlanBytes = 16 << 10

// DecodeProjectSellingPointsPlan is shared by the Workbench and model qualification.
// A successful decision either specifies a count or returns a clarification.
func DecodeProjectSellingPointsPlan(raw string) (count int, question string, err error) {
	if len(raw) > maxProjectSellingPointsPlanBytes || !utf8.ValidString(raw) {
		return 0, "", TextInvalidText
	}
	var reply struct {
		Decision *struct {
			Mode     *string         `json:"mode"`
			Count    json.RawMessage `json:"count"`
			Question json.RawMessage `json:"question"`
		} `json:"decision"`
	}
	data := []byte(raw)
	if !json.Valid(data) {
		return 0, "", TextInvalidJSON
	}
	violations, err := strict.UnmarshalStrict(data, &reply)
	if err != nil || len(violations) != 0 || reply.Decision == nil || reply.Decision.Mode == nil {
		return 0, "", TextInvalidFields
	}
	decision := reply.Decision
	switch *decision.Mode {
	case "READY":
		var selected string
		if decision.Question != nil || json.Unmarshal(decision.Count, &selected) != nil {
			return 0, "", TextInvalidFields
		}
		switch selected {
		case "ONE":
			return 1, "", nil
		case "TWO":
			return 2, "", nil
		default:
			return 0, "", TextInvalidFields
		}
	case "CLARIFY":
		var question *string
		if decision.Count != nil || json.Unmarshal(decision.Question, &question) != nil || question == nil {
			return 0, "", TextInvalidFields
		}
		if *question == "" {
			return 0, "", TextEmpty
		}
		if strings.TrimSpace(*question) != *question {
			return 0, "", TextOuterWhitespace
		}
		return 0, *question, nil
	default:
		return 0, "", TextInvalidMode
	}
}
