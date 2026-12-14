package aicapability

import (
	"encoding/json"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// IntakeSourceTable is serialized by the Workbench from a verified snapshot.
// No application or provider can supply a response schema through this table.
type IntakeSourceTable struct {
	Photos     []string          `json:"photos"`
	References []string          `json:"references"`
	Text       map[string]string `json:"text"`
	Goal       string            `json:"goal"`
	Style      string            `json:"style"`
	Unquoted   []string          `json:"unquoted,omitempty"`
}

var firstPhotoAlias = regexp.MustCompile("^P1-[0-9a-f]{12}$")
var textAlias = regexp.MustCompile("^[NA][1-9][0-9]*-[0-9a-f]{12}$")

// IntakeResponseSchema specializes only the frozen, server-owned v2 template.
// The same exact prompt and output revision feed the quote and wire guard.
func (in TextInputIdentity) IntakeResponseSchema() (string, error) {
	if !in.IntakeProposal() || in.Profile.PromptVersion != IntakeProposalPromptV2 {
		return "", ErrTextEnvelope
	}
	if in.Profile.OutputSchemaVersion == IntakeProposalOutputV2 {
		return intakeProposalSchema, nil
	}
	var table IntakeSourceTable
	if !decodeIntakeSourceTable(in.Prompt, &table) || len(table.Photos) == 0 || len(table.Photos)+len(table.References) != len(in.Images) || !firstPhotoAlias.MatchString(table.Photos[0]) || table.Text == nil {
		return "", ErrTextEnvelope
	}
	suffix := table.Photos[0][2:]
	photos := make([]any, 0, len(table.Photos))
	sources := make([]any, 0, len(in.Images))
	for i, id := range table.Photos {
		if id != "P"+strconv.Itoa(i+1)+suffix {
			return "", ErrTextEnvelope
		}
		photos = append(photos, id)
		sources = append(sources, id)
	}
	for i, id := range table.References {
		if id != "R"+strconv.Itoa(i+1)+suffix {
			return "", ErrTextEnvelope
		}
		sources = append(sources, id)
	}
	texts := []any{""}
	for _, id := range slices.Sorted(maps.Keys(table.Text)) {
		if !textAlias.MatchString(id) || !strings.HasSuffix(id, suffix) || strings.TrimSpace(table.Text[id]) == "" {
			return "", ErrTextEnvelope
		}
		texts = append(texts, id)
	}
	var schema map[string]any
	if json.Unmarshal([]byte(intakeProposalSchema), &schema) != nil {
		return "", ErrTextEnvelope
	}
	defs, ok := schema["$defs"].(map[string]any)
	if !ok {
		return "", ErrTextEnvelope
	}
	for _, name := range []string{"suggestion", "variant"} {
		if !setIntakeEnum(defs, name, "text", "", texts) || !setIntakeEnum(defs, name, "sources", "items", sources) {
			return "", ErrTextEnvelope
		}
	}
	if !setIntakeEnum(defs, "photo", "id", "", photos) {
		return "", ErrTextEnvelope
	}
	for _, name := range []string{"price", "stock"} {
		if len(texts) == 1 {
			props := intakeDefinitionProperties(defs, "variant")
			if _, ok := props[name]; !ok {
				return "", ErrTextEnvelope
			}
			props[name] = map[string]any{"type": "null"}
			delete(defs, name)
		} else if !setIntakeEnum(defs, name, "text", "", texts[1:]) {
			return "", ErrTextEnvelope
		}
	}
	raw, err := json.Marshal(schema)
	if err != nil || len(IntakeResponseFormat(string(raw))) > 16<<10 {
		return "", ErrTextEnvelope
	}
	return string(raw), nil
}

func intakeDefinitionProperties(defs map[string]any, definition string) map[string]any {
	def, _ := defs[definition].(map[string]any)
	props, _ := def["properties"].(map[string]any)
	return props
}

func setIntakeEnum(defs map[string]any, definition, property, child string, values []any) bool {
	target, ok := intakeDefinitionProperties(defs, definition)[property].(map[string]any)
	if ok && child != "" {
		target, ok = target[child].(map[string]any)
	}
	if ok {
		target["enum"] = values
	}
	return ok
}

// Decode only the known closed source table. The text properties are its only
// nested object; duplicate names are rejected before any later decoding.
func decodeIntakeSourceTable(raw string, table *IntakeSourceTable) bool {
	d := json.NewDecoder(strings.NewReader(raw))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] {
			return false
		}
		seen[name] = true
		switch name {
		case "photos":
			err = d.Decode(&table.Photos)
		case "references":
			err = d.Decode(&table.References)
		case "goal":
			err = d.Decode(&table.Goal)
		case "style":
			err = d.Decode(&table.Style)
		case "unquoted":
			err = d.Decode(&table.Unquoted)
		case "text":
			if !decodeIntakeSourceText(d, table) {
				return false
			}
		default:
			return false
		}
		if err != nil {
			return false
		}
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return false
	}
	_, err = d.Token()
	return err == io.EOF
}

func decodeIntakeSourceText(d *json.Decoder, table *IntakeSourceTable) bool {
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return false
	}
	table.Text = make(map[string]string)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return false
		}
		if _, found := table.Text[name]; found {
			return false
		}
		var value string
		if d.Decode(&value) != nil {
			return false
		}
		table.Text[name] = value
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}')
}
