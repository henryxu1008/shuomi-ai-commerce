package aicapability

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"sync"
	"unicode/utf8"

	"github.com/invopop/jsonschema"
	js "github.com/santhosh-tekuri/jsonschema/v6"
	strict "sigs.k8s.io/json"
)

//go:embed intake_proposal_v2.json
var intakeProposalSchema string

func IntakeProposalFormat() string { return IntakeResponseFormat(intakeProposalSchema) }
func IntakeResponseFormat(schema string) string {
	return `{"type":"json_schema","json_schema":{"name":"own_intake_proposal","schema":` + schema + `,"strict":true}}`
}

// Extend each version from the original format. Keep prior schemas, prompts
// and response digests stable when reopening archived suggestions.
func withProposalField(base, key, raw string) string {
	var schema jsonschema.Schema
	if json.Unmarshal([]byte(base), &schema) != nil {
		return ""
	}
	var scene jsonschema.Schema
	if json.Unmarshal([]byte(raw), &scene) != nil {
		return ""
	}
	schema.Properties.Set(key, &scene)
	schema.Required = append(schema.Required, key)
	data, err := json.Marshal(schema)
	if err != nil {
		return ""
	}
	return string(data)
}

var sceneProposalSchema = sync.OnceValue(func() string {
	return withProposalField(intakeProposalSchema, "scene", `{"anyOf":[{"type":"object","properties":{"value":{"type":"string"},"id":{"type":"string"}},"required":["value","id"],"additionalProperties":false},{"type":"null"}]}`)
})
var reviewProposalSchema = sync.OnceValue(func() string {
	return withProposalField(intakeProposalSchema, "sceneReview", assessment)
})

const assessment = `{"type":"object","properties":{"decision":{"type":"string","enum":["covered","recommend","photograph","unnecessary","unsure"]},"value":{"type":"string"},"id":{"type":"string"}},"required":["decision","value","id"],"additionalProperties":false}`

var galleryRoles = [...]string{"product_identity", "structure", "detail_closeup", "product_overview", "key_benefits"}
var galleryProposalSchema = sync.OnceValue(func() string {
	props := make(map[string]json.RawMessage)
	for _, key := range galleryRoles {
		props[key] = json.RawMessage(`{"$ref":"#/$defs/shot"}`)
	}
	raw, _ := json.Marshal(map[string]any{"type": "object", "properties": props, "required": galleryRoles, "additionalProperties": false})
	var schema jsonschema.Schema
	if json.Unmarshal([]byte(withProposalField(reviewProposalSchema(), "gallery", string(raw))), &schema) != nil {
		return ""
	}
	schema.Definitions["shot"] = schema.Properties.Value("sceneReview")
	schema.Properties.Set("sceneReview", &jsonschema.Schema{Ref: "#/$defs/shot"})
	data, _ := json.Marshal(schema)
	return string(data)
})

func GalleryProposalFormat() string { return IntakeResponseFormat(galleryProposalSchema()) }

var compiledGallery = sync.OnceValues(func() (*js.Schema, error) { return compileIntake(galleryProposalSchema()) })

func ReviewProposalFormat() string { return IntakeResponseFormat(reviewProposalSchema()) }

var compiledIntake = sync.OnceValues(func() (*js.Schema, error) { return compileIntake(intakeProposalSchema) })
var compiledReview = sync.OnceValues(func() (*js.Schema, error) { return compileIntake(reviewProposalSchema()) })
var compiledScene = sync.OnceValues(func() (*js.Schema, error) { return compileIntake(sceneProposalSchema()) })

func compileIntake(raw string) (*js.Schema, error) {
	c := js.NewCompiler()
	c.UseLoader(js.SchemeURLLoader{})
	schema, e := js.UnmarshalJSON(bytes.NewReader([]byte(raw)))
	if e != nil {
		return nil, e
	}
	if e = c.AddResource("urn:own-intake-v2", schema); e != nil {
		return nil, e
	}
	return c.Compile("urn:own-intake-v2")
}

// Never trust a supplier's assertion that it returned a conforming response.
func ValidIntakeResponse(raw []byte) bool { return ValidProposalResponse(raw, IntakeProposalOutputV2) }
func ValidProposalResponse(raw []byte, output string) bool {
	if len(raw) == 0 || len(raw) > 28<<10 || !utf8.Valid(raw) {
		return false
	}
	var data any
	errs, err := strict.UnmarshalStrict(raw, &data, strict.DisallowDuplicateFields)
	if err != nil || len(errs) > 0 {
		return false
	}
	compile := compiledIntake
	if output == IntakeProposalOutputScene {
		compile = compiledScene
	} else if output == IntakeProposalOutputReview {
		compile = compiledReview
	} else if output == IntakeProposalOutputGallery {
		compile = compiledGallery
	}
	schema, e := compile()
	return e == nil && schema.Validate(data) == nil
}
