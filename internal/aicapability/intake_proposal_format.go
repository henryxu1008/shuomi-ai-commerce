package aicapability

import _ "embed"

//go:embed intake_proposal_v2.json
var intakeProposalSchema string

func IntakeProposalSchema() string { return intakeProposalSchema }

func IntakeProposalFormat() string { return IntakeResponseFormat(intakeProposalSchema) }
func IntakeResponseFormat(schema string) string {
	return `{"type":"json_schema","json_schema":{"name":"own_intake_proposal","schema":` + schema + `,"strict":true}}`
}
