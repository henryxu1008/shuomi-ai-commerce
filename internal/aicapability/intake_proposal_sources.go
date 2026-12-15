package aicapability

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/invopop/jsonschema"
	strict "sigs.k8s.io/json"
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
	errs, err := strict.UnmarshalStrict([]byte(in.Prompt), &table, strict.DisallowDuplicateFields, strict.DisallowUnknownFields)
	if err != nil || len(errs) > 0 || len(table.Photos) == 0 || len(table.Photos)+len(table.References) != len(in.Images) || !firstPhotoAlias.MatchString(table.Photos[0]) || table.Text == nil {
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
	var schema jsonschema.Schema
	base := intakeProposalSchema
	if in.Profile.OutputSchemaVersion == IntakeProposalOutputScene {
		base = sceneProposalSchema()
	} else if in.Profile.OutputSchemaVersion == IntakeProposalOutputReview {
		base = reviewProposalSchema()
	} else if in.Profile.OutputSchemaVersion == IntakeProposalOutputGallery {
		base = galleryProposalSchema()
	}
	if json.Unmarshal([]byte(base), &schema) != nil {
		return "", ErrTextEnvelope
	}
	defs := schema.Definitions
	for _, name := range []string{"suggestion", "variant"} {
		props := defs[name].Properties
		props.Value("text").Enum = texts
		props.Value("sources").Items.Enum = sources
	}
	defs["photo"].Properties.Value("id").Enum = photos
	if in.Profile.OutputSchemaVersion == IntakeProposalOutputScene {
		schema.Properties.Value("scene").AnyOf[0].Properties.Value("id").Enum = photos
	} else if in.Profile.OutputSchemaVersion == IntakeProposalOutputReview || in.Profile.OutputSchemaVersion == IntakeProposalOutputGallery {
		schema.Properties.Value("sceneReview").Properties.Value("id").Enum = photos
	}
	if in.Profile.OutputSchemaVersion == IntakeProposalOutputGallery {
		for _, role := range galleryRoles {
			schema.Properties.Value("gallery").Properties.Value(role).Properties.Value("id").Enum = photos
		}
	}
	for _, name := range []string{"price", "stock"} {
		if len(texts) == 1 {
			defs["variant"].Properties.Set(name, &jsonschema.Schema{Type: "null"})
			delete(defs, name)
		} else {
			defs[name].Properties.Value("text").Enum = texts[1:]
		}
	}
	raw, err := json.Marshal(schema)
	if err != nil || len(IntakeResponseFormat(string(raw))) > 16<<10 {
		return "", ErrTextEnvelope
	}
	return string(raw), nil
}
