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
	var schema intakeSchema
	base := intakeProposalSchema
	if in.Profile.OutputSchemaVersion == IntakeProposalOutputScene {
		base = SceneProposalSchema()
	} else if in.Profile.OutputSchemaVersion == IntakeProposalOutputReview {
		base = ReviewProposalSchema()
	} else if in.Profile.OutputSchemaVersion == IntakeProposalOutputGallery {
		base = GalleryProposalSchema()
	} else if in.Profile.OutputSchemaVersion == IntakeProposalOutputExpansion {
		base = ExpansionProposalSchema()
	}
	if json.Unmarshal([]byte(base), &schema) != nil {
		return "", ErrTextEnvelope
	}
	defs := schema.Definitions
	for _, name := range []string{"suggestion", "variant"} {
		props := defs[name].Properties
		props.Text.Enum = texts
		props.Sources.Items.Enum = sources
	}
	defs["photo"].Properties.ID.Enum = photos
	if in.Profile.OutputSchemaVersion == IntakeProposalOutputScene {
		schema.Properties.Scene.AnyOf[0].Properties.ID.Enum = photos
	} else if in.Profile.OutputSchemaVersion == IntakeProposalOutputReview {
		schema.Properties.SceneReview.Properties.ID.Enum = photos
	} else if in.Profile.OutputSchemaVersion == IntakeProposalOutputGallery {
		defs["shot"].Properties.ID.Enum = photos
	}
	if len(texts) == 1 {
		defs["variant"].Properties.Price = &intakeSchema{Type: "null"}
		defs["variant"].Properties.Stock = &intakeSchema{Type: "null"}
		delete(defs, "price")
		delete(defs, "stock")
	} else {
		defs["price"].Properties.Text.Enum = texts[1:]
		defs["stock"].Properties.Text.Enum = texts[1:]
	}
	if in.Profile.OutputSchemaVersion == IntakeProposalOutputExpansion {
		defs["shot"].Properties.ID.Enum = photos
		exp := schema.Properties.Expansion
		if len(texts) == 1 {
			schema.Properties.Expansion = &intakeSchema{Type: "null"}
		} else {
			fields := exp.AnyOf[0].Properties
			fields.Frames.Items.Properties.ID.Enum = photos
			// Keep repeated text aliases within the original wire limit.
			defs["sourceText"] = defs["price"].Properties.Text
			defs["optionalText"] = defs["suggestion"].Properties.Text
			fields.Text = &intakeSchema{Ref: "#/$defs/sourceText"}
			fields.StyleText = fields.Text
			for _, name := range []string{"price", "stock"} {
				defs[name].Properties.Text = fields.Text
			}
			for _, name := range []string{"suggestion", "variant"} {
				defs[name].Properties.Text = &intakeSchema{Ref: "#/$defs/optionalText"}
			}
		}
	}
	raw, err := json.Marshal(schema)
	if err != nil || len(IntakeResponseFormat(string(raw))) > 16<<10 {
		return "", ErrTextEnvelope
	}
	return string(raw), nil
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
