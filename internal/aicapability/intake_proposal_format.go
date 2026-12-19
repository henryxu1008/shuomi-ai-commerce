package aicapability

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed intake_proposal_v2.json
var intakeProposalSchema string

func IntakeProposalSchema() string { return intakeProposalSchema }

func IntakeProposalFormat() string { return IntakeResponseFormat(intakeProposalSchema) }
func IntakeResponseFormat(schema string) string {
	return `{"type":"json_schema","json_schema":{"name":"own_intake_proposal","schema":` + schema + `,"strict":true}}`
}

// Frozen proposals include the encoded schema in the route and quote digests.
// Preserve property order for each closed shape, including the sorted gallery
// keys (which differ from the display order in required).
type intakeSchema struct {
	Ref                  string                   `json:"$ref,omitempty"`
	Definitions          map[string]*intakeSchema `json:"$defs,omitempty"`
	AnyOf                []*intakeSchema          `json:"anyOf,omitempty"`
	Items                *intakeSchema            `json:"items,omitempty"`
	Properties           *intakeFields            `json:"properties,omitempty"`
	AdditionalProperties *bool                    `json:"additionalProperties,omitempty"`
	Type                 string                   `json:"type,omitempty"`
	Enum                 []any                    `json:"enum,omitempty"`
	Required             []string                 `json:"required,omitempty"`
}

type intakeFields struct {
	Expansion       *intakeSchema `json:"expansion,omitempty"`
	Total           *intakeSchema `json:"total,omitempty"`
	Style           *intakeSchema `json:"style,omitempty"`
	StyleText       *intakeSchema `json:"styleText,omitempty"`
	Frames          *intakeSchema `json:"frames,omitempty"`
	Purpose         *intakeSchema `json:"purpose,omitempty"`
	Title           *intakeSchema `json:"title,omitempty"`
	Description     *intakeSchema `json:"description,omitempty"`
	Brand           *intakeSchema `json:"brand,omitempty"`
	Attributes      *intakeSchema `json:"attributes,omitempty"`
	Variants        *intakeSchema `json:"variants,omitempty"`
	Photos          *intakeSchema `json:"photos,omitempty"`
	Questions       *intakeSchema `json:"questions,omitempty"`
	Gaps            *intakeSchema `json:"gaps,omitempty"`
	Scene           *intakeSchema `json:"scene,omitempty"`
	SceneReview     *intakeSchema `json:"sceneReview,omitempty"`
	Gallery         *intakeSchema `json:"gallery,omitempty"`
	Name            *intakeSchema `json:"name,omitempty"`
	Suggestion      *intakeSchema `json:"suggestion,omitempty"`
	Decision        *intakeSchema `json:"decision,omitempty"`
	Value           *intakeSchema `json:"value,omitempty"`
	ID              *intakeSchema `json:"id,omitempty"`
	Use             *intakeSchema `json:"use,omitempty"`
	Variant         *intakeSchema `json:"variant,omitempty"`
	Reason          *intakeSchema `json:"reason,omitempty"`
	Amount          *intakeSchema `json:"amount,omitempty"`
	Currency        *intakeSchema `json:"currency,omitempty"`
	Quantity        *intakeSchema `json:"quantity,omitempty"`
	Sku             *intakeSchema `json:"sku,omitempty"`
	Price           *intakeSchema `json:"price,omitempty"`
	Stock           *intakeSchema `json:"stock,omitempty"`
	Sources         *intakeSchema `json:"sources,omitempty"`
	Text            *intakeSchema `json:"text,omitempty"`
	DetailCloseup   *intakeSchema `json:"detail_closeup,omitempty"`
	KeyBenefits     *intakeSchema `json:"key_benefits,omitempty"`
	ProductIdentity *intakeSchema `json:"product_identity,omitempty"`
	ProductOverview *intakeSchema `json:"product_overview,omitempty"`
	Structure       *intakeSchema `json:"structure,omitempty"`
}

// Extend each version from the original format. Keep prior schemas, prompts
// and response digests stable when reopening archived suggestions.
func withProposalField(base, key, raw string) string {
	var schema intakeSchema
	if json.Unmarshal([]byte(base), &schema) != nil {
		return ""
	}
	var scene intakeSchema
	if json.Unmarshal([]byte(raw), &scene) != nil {
		return ""
	}
	switch key {
	case "scene":
		schema.Properties.Scene = &scene
	case "sceneReview":
		schema.Properties.SceneReview = &scene
	case "expansion":
		schema.Properties.Expansion = &scene
	case "gallery":
		schema.Properties.Gallery = &scene
	default:
		return ""
	}
	schema.Required = append(schema.Required, key)
	data, err := json.Marshal(schema)
	if err != nil {
		return ""
	}
	return string(data)
}

func SceneProposalSchema() string { return sceneProposalSchema() }

var sceneProposalSchema = sync.OnceValue(func() string {
	return withProposalField(intakeProposalSchema, "scene", `{"anyOf":[{"type":"object","properties":{"value":{"type":"string"},"id":{"type":"string"}},"required":["value","id"],"additionalProperties":false},{"type":"null"}]}`)
})

func ReviewProposalSchema() string { return reviewProposalSchema() }

var reviewProposalSchema = sync.OnceValue(func() string {
	return withProposalField(intakeProposalSchema, "sceneReview", assessment)
})

const assessment = `{"type":"object","properties":{"decision":{"type":"string","enum":["covered","recommend","photograph","unnecessary","unsure"]},"value":{"type":"string"},"id":{"type":"string"}},"required":["decision","value","id"],"additionalProperties":false}`

var galleryRoles = [...]string{"product_identity", "structure", "detail_closeup", "product_overview", "key_benefits"}

func GalleryProposalSchema() string { return galleryProposalSchema() }

var galleryProposalSchema = sync.OnceValue(func() string {
	props := make(map[string]json.RawMessage)
	for _, key := range galleryRoles {
		props[key] = json.RawMessage(`{"$ref":"#/$defs/shot"}`)
	}
	raw, _ := json.Marshal(map[string]any{"type": "object", "properties": props, "required": galleryRoles, "additionalProperties": false})
	var schema intakeSchema
	if json.Unmarshal([]byte(withProposalField(ReviewProposalSchema(), "gallery", string(raw))), &schema) != nil {
		return ""
	}
	schema.Definitions["shot"] = schema.Properties.SceneReview
	schema.Properties.SceneReview = &intakeSchema{Ref: "#/$defs/shot"}
	data, _ := json.Marshal(schema)
	return string(data)
})

func ExpansionProposalSchema() string { return expansionProposalSchema() }

var expansionProposalSchema = sync.OnceValue(func() string {
	return withProposalField(GalleryProposalSchema(), "expansion", `{"anyOf":[{"type":"object","properties":{"total":{"type":"integer"},"style":{"type":"string"},"styleText":{"type":"string"},"text":{"type":"string"},"frames":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"},"purpose":{"type":"string","enum":["usage_scene","structure","product_overview","key_benefits","detail_closeup"]},"value":{"type":"string"}},"required":["id","purpose","value"],"additionalProperties":false}}},"required":["total","style","styleText","text","frames"],"additionalProperties":false},{"type":"null"}]}`)
})

func GalleryProposalFormat() string { return IntakeResponseFormat(GalleryProposalSchema()) }

func ReviewProposalFormat() string { return IntakeResponseFormat(ReviewProposalSchema()) }
