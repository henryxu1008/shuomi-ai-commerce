package aicapability

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"github.com/invopop/jsonschema"

	js "github.com/santhosh-tekuri/jsonschema/v6"
	strict "sigs.k8s.io/json"
	"sync"
	"unicode/utf8"
)

//go:embed intake_proposal_v2.json
var intakeProposalSchema string

func IntakeProposalFormat() string { return IntakeResponseFormat(intakeProposalSchema) }
func IntakeResponseFormat(schema string) string {
	return `{"type":"json_schema","json_schema":{"name":"own_intake_proposal","schema":` + schema + `,"strict":true}}`
}

// New analyses have one optional suggestion for a scene based on an actual
// public product photo. Do not reinterpret archived responses or change their digests.
var sceneProposalSchema = sync.OnceValue(func() string {
	var schema jsonschema.Schema
	if json.Unmarshal([]byte(intakeProposalSchema), &schema) != nil {
		return ""
	}
	var scene jsonschema.Schema
	if json.Unmarshal([]byte(`{"anyOf":[{"type":"object","properties":{"value":{"type":"string"},"id":{"type":"string"}},"required":["value","id"],"additionalProperties":false},{"type":"null"}]}`), &scene) != nil {
		return ""
	}
	schema.Properties.Set("scene", &scene)
	schema.Required = append(schema.Required, "scene")
	data, err := json.Marshal(schema)
	if err != nil {
		return ""
	}
	return string(data)
})

func SceneProposalFormat() string { return IntakeResponseFormat(sceneProposalSchema()) }

var compiledIntake = sync.OnceValues(func() (*js.Schema, error) { return compileIntake(intakeProposalSchema) })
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
	}
	schema, e := compile()
	return e == nil && schema.Validate(data) == nil
}
