package aicapability

import (
	"bytes"
	_ "embed"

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

var compiledIntake = sync.OnceValues(func() (*js.Schema, error) {
	c := js.NewCompiler()
	c.UseLoader(js.SchemeURLLoader{})
	schema, e := js.UnmarshalJSON(bytes.NewReader([]byte(intakeProposalSchema)))
	if e != nil {
		return nil, e
	}
	if e = c.AddResource("urn:own-intake-v2", schema); e != nil {
		return nil, e
	}
	return c.Compile("urn:own-intake-v2")
})

// Never trust a supplier's assertion that it returned a conforming response.
func ValidIntakeResponse(raw []byte) bool {
	if len(raw) == 0 || len(raw) > 28<<10 || !utf8.Valid(raw) {
		return false
	}
	var data any
	errs, err := strict.UnmarshalStrict(raw, &data, strict.DisallowDuplicateFields)
	if err != nil || len(errs) > 0 {
		return false
	}
	schema, e := compiledIntake()
	return e == nil && schema.Validate(data) == nil
}
