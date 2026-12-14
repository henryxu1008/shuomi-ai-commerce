package aicapability

import "testing"

func TestDecodeIntakeSourceTableIsClosed(t *testing.T) {
	for _, c := range []struct {
		name, input string
		valid       bool
	}{
		{"source table", `{"photos":["P1-123456789abc"],"references":[],"text":{"N1-123456789abc":"note"},"goal":"","style":""}`, true},
		{"no text", `{"photos":["P1-123456789abc"],"text":{}}`, true},
		{"duplicate source list", `{"photos":[],"photos":[],"text":{}}`, false},
		{"duplicate text handle", `{"photos":[],"text":{"N1":"a","\u004e1":"b"}}`, false},
		{"unknown field", `{"photos":[],"text":{},"schema":{}}`, false},
		{"case variant", `{"Photos":[],"text":{}}`, false},
		{"trailing payload", `{"photos":[],"text":{}}{}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var table IntakeSourceTable
			if got := decodeIntakeSourceTable(c.input, &table); got != c.valid {
				t.Fatalf("decode returned %v, want %v", got, c.valid)
			}
		})
	}
}
