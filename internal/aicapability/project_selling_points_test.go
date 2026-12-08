package aicapability

import (
	"encoding/json"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func TestProjectSellingPointsUsesOnlyBoundedPlanFormat(t *testing.T) {
	var wire struct {
		Format struct {
			Schema any
		}
	}
	require.NoError(t, json.Unmarshal([]byte(ProjectSellingPointsFormat(OperationAIWorkbenchChatPlan)), &wire))
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	require.NoError(t, compiler.AddResource("urn:project-selling-points-plan", wire.Format.Schema))
	schema, err := compiler.Compile("urn:project-selling-points-plan")
	require.NoError(t, err)
	for _, tc := range []struct {
		response string
		valid    bool
	}{
		{`{"decision":{"mode":"READY","count":"ONE"}}`, true},
		{`{"decision":{"mode":"READY","count":"TWO"}}`, true},
		{`{"decision":{"mode":"CLARIFY","question":"How many?"}}`, true},
		{`{"decision":{"mode":"READY","count":"ONE","question":null}}`, false},
		{`{"decision":{"mode":"READY","count":1.0}}`, false},
		{`{"decision":{"mode":"CLARIFY","count":"ONE","question":"How many?"}}`, false},
		{`{"decision":{"mode":"CLARIFY","question":""}}`, false},
		{`{"mode":"READY","count":1,"question":""}`, false},
	} {
		var payload any
		require.NoError(t, json.Unmarshal([]byte(tc.response), &payload))
		require.Equal(t, tc.valid, schema.Validate(payload) == nil, tc.response)
	}

	current := ModelProfile{PromptVersion: ProjectSellingPointsBriefPlanPromptVersion, OutputSchemaVersion: ProjectSellingPointsPlanSchemaVersion}
	require.Equal(t, OperationAIWorkbenchChatPlan, current.ProjectSellingPointsOperation())
	for _, version := range []string{"v1", "v2", "v3"} {
		retired := ModelProfile{PromptVersion: "project-selling-points-plan-context-" + version, OutputSchemaVersion: "project-selling-points-plan-decision-" + version}
		require.True(t, retired.HasProjectSellingPointsVersion(), "retired requests must not enter ordinary planning")
		require.True(t, retired.IsRetiredProjectSellingPointsPlan(), "stored old receipts must be readable")
		require.Empty(t, retired.ProjectSellingPointsOperation(), "the retired schema cannot dispatch")
	}
}
