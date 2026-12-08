package einomodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/require"
)

func TestModelActionStrictRejectionDistinguishesProtocolFailures(t *testing.T) {
	for _, tc := range []struct{ name, raw, code, field string }{
		{"unknown root", `{"Kind":"propose","private_product_note":"secret product copy"}`, "unknown_field", "Action"},
		{"unknown nested", `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"secret product copy","private_key":"private_value"}]}}`, "unknown_field", "Candidate.Changes"},
		{"wrong case", `{"kind":"interrupt"}`, "unknown_field", "Kind"},
		{"duplicate root", `{"Kind":"interrupt","Kind":"propose"}`, "duplicate_field", "Kind"},
		{"duplicate nested", `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"secret first","Value":"secret second"}]}}`, "duplicate_field", "Candidate.Changes.Value"},
		{"mixed", `{"Kind":"interrupt","Kind":"propose","private_key":"secret product copy"}`, "unknown_and_duplicate_fields", "Kind"},
		{"duplicate unknown key", `{"Kind":"interrupt","private_key":"secret first","private_key":"secret second"}`, "unknown_and_duplicate_fields", "Action"},
		{"protocol-shaped unknown key", `{"Kind":"interrupt","Candidate.Changes[0].Value":"secret product copy"}`, "unknown_field", "Candidate.Changes.Value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			action, err := decodeModelAction(tc.raw)
			require.ErrorIs(t, err, governed.ErrInvalid)
			require.Equal(t, agent.Action{}, action, "a diagnostic decode must never admit rejected output")
			var rejection *actionOutputError
			require.ErrorAs(t, err, &rejection)
			require.Equal(t, tc.code, rejection.Code)
			require.Equal(t, tc.field, rejection.Field)
			require.NotContains(t, err.Error(), "private_")
			require.NotContains(t, err.Error(), "secret")
		})
	}
}

func TestSharedProjectSellingPointsUseReviewTextBound(t *testing.T) {
	point := strings.Repeat("𠮷", 1024)
	encode := func(value string) string {
		raw, err := json.Marshal(sellingPointsOutput{
			Mode: "PROPOSE", SellingPoints: []string{value}, EvidenceIDs: []string{aicapability.ProjectSellingPointsSourceAlias}, Unresolved: []string{},
		})
		require.NoError(t, err)
		return string(raw)
	}
	raw := encode(point)
	action, err := decodeProjectSellingPointsForCount(raw, 1, aicapability.ProjectSellingPointsContentPromptVersion)
	require.NoError(t, err)
	var points []string
	require.NoError(t, json.Unmarshal([]byte(action.Candidate.Changes[0].Value), &points))
	require.Equal(t, []string{point}, points)

	_, err = decodeProjectSellingPointsForCount(encode(point+"a"), 1, aicapability.ProjectSellingPointsContentPromptVersion)
	require.ErrorIs(t, err, governed.ErrInvalid)
	_, err = decodeProjectSellingPointsForCount(raw, 1, aicapability.ProjectSellingPointsContentPromptV1)
	var rejection *actionOutputError
	require.ErrorAs(t, err, &rejection)
	require.Equal(t, "item_too_long", rejection.Reason)

	require.Contains(t, sharedProjectSellingPointsInstructions(1, aicapability.ProjectSellingPointsContentPromptV1), "Each point is at most 96 characters.")
	require.NotContains(t, sharedProjectSellingPointsInstructions(1, aicapability.ProjectSellingPointsContentPromptVersion), "96")
}

func TestShortProjectSellingPointsEnforceFrozenCount(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		accepted  bool
	}{
		{"two points", `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel body"],"evidence_ids":["canonical"],"unresolved":[]}`, true},
		{"one point", `{"mode":"PROPOSE","selling_points":["600 mL capacity"],"evidence_ids":["canonical"],"unresolved":[]}`, false},
		{"three points", `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel body","Steel construction"],"evidence_ids":["canonical"],"unresolved":[]}`, false},
		{"too long", `{"mode":"PROPOSE","selling_points":["` + strings.Repeat("a", 97) + `","Stainless steel body"],"evidence_ids":["canonical"],"unresolved":[]}`, false},
		{"duplicate citation", `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel body"],"evidence_ids":["canonical","canonical"],"unresolved":[]}`, false},
		{"insufficient facts", `{"mode":"INTERRUPT","selling_points":[],"evidence_ids":[],"unresolved":["Not enough verified facts"]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			action, err := decodeProjectSellingPointsForCount(tc.raw, 2, "")
			if tc.accepted {
				require.NoError(t, err)
				require.NotEmpty(t, action.Kind)
				return
			}
			require.ErrorIs(t, err, governed.ErrInvalid)
			require.Equal(t, agent.Action{}, action)
		})
	}
}

func TestModelActionRejectionLogContainsOnlyProtocolMetadata(t *testing.T) {
	logger := logrus.StandardLogger()
	previousHooks := logger.ReplaceHooks(make(logrus.LevelHooks))
	defer logger.ReplaceHooks(previousHooks)
	hook := logtest.NewGlobal()
	raw := `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"private value","do not leak this key":"private details"}]}}`
	_, err := decodeModelAction(raw)
	require.Error(t, err)
	reportActionOutputFailure(context.Background(), "invocation-private", raw, err)
	entry := hook.LastEntry()
	require.NotNil(t, entry)
	require.Len(t, entry.Data, 6)
	require.Equal(t, "unknown_field", entry.Data["category"])
	require.Equal(t, "Candidate.Changes", entry.Data["field"])
	invocationHash, outputHash := sha256.Sum256([]byte("invocation-private")), sha256.Sum256([]byte(raw))
	require.Equal(t, hex.EncodeToString(invocationHash[:]), entry.Data["invocation_id_hash"])
	require.Equal(t, hex.EncodeToString(outputHash[:]), entry.Data["output_hash"])
	encoded, err := json.Marshal(entry.Data)
	require.NoError(t, err)
	for _, private := range []string{"private value", "private details", "do not leak this key", "invocation-private"} {
		require.NotContains(t, string(encoded), private)
	}
}

func TestModelActionStrictDiagnosticsPreserveValidEnglishCopy(t *testing.T) {
	raw := `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"DRÖNA \"box\" — it's dark grey","EvidenceIDs":["source-1"]},{"Field":"selling_points","Value":"[\"Fabric storage\",\"Fits the product's purpose\"]","EvidenceIDs":["source-1"]}]}}`
	action, err := decodeModelAction(raw)
	require.NoError(t, err)
	require.Equal(t, `DRÖNA "box" — it's dark grey`, action.Candidate.Changes[0].Value)
	require.JSONEq(t, `["Fabric storage","Fits the product's purpose"]`, action.Candidate.Changes[1].Value)
}

func TestModelActionTypeRejectionIdentifiesTheContractWithoutRetainingContent(t *testing.T) {
	for _, tc := range []struct{ raw, field string }{
		{`{"Kind":"propose","Candidate":{"Changes":[{"Field":"selling_points","Value":["private product text"],"EvidenceIDs":[]}]}}`, "Candidate.Changes.Value"},
		{`{"Kind":"propose","Confidence":[{"Field":"description","Value":"private product text","Known":true}]}`, "Confidence.Value"},
	} {
		_, err := decodeModelAction(tc.raw)
		require.ErrorIs(t, err, governed.ErrInvalid)
		var rejection *actionOutputError
		require.True(t, errors.As(err, &rejection))
		require.Equal(t, "json_type", rejection.Code)
		require.Equal(t, tc.field, rejection.Field)
		require.NotContains(t, err.Error(), "private product text")
	}
	for _, raw := range []string{`{"Kind":"propose","private_unknown_key":"secret"}`, `{"Kind":"tool","Kind":"propose"}`, "```json\n{}\n```"} {
		_, err := decodeModelAction(raw)
		require.ErrorIs(t, err, governed.ErrInvalid)
		require.NotContains(t, err.Error(), "private_unknown_key")
		require.NotContains(t, err.Error(), "secret")
	}
}

func TestModelActionAcceptsOnlyTheCanonicalStringEncodedArray(t *testing.T) {
	for _, line := range strings.Split(contentTextSystem, "\n") {
		if strings.HasPrefix(line, `{"Kind":"propose"`) {
			action, err := decodeModelAction(line)
			require.NoError(t, err)
			require.Equal(t, "propose", action.Kind)
			require.Len(t, action.Candidate.Changes, 4)
		}
	}
}

func TestProjectSellingPointsConsumesNativeArrays(t *testing.T) {
	action, err := decodeProjectSellingPoints(`{"mode":"PROPOSE","selling_points":["Steel body & lid","600 mL"],"evidence_ids":["canonical"],"unresolved":[]}`)
	require.NoError(t, err)
	require.Equal(t, "propose", action.Kind)
	require.Len(t, action.Candidate.Changes, 1)
	require.Equal(t, "selling_points", action.Candidate.Changes[0].Field)
	require.Equal(t, `["Steel body & lid","600 mL"]`, action.Candidate.Changes[0].Value)
	require.Equal(t, []string{"canonical"}, action.Candidate.Changes[0].EvidenceIDs)

	action, err = decodeProjectSellingPoints(`{"mode":"INTERRUPT","selling_points":[],"evidence_ids":[],"unresolved":["Confirm the material"]}`)
	require.NoError(t, err)
	require.Equal(t, "interrupt", action.Kind)
	for _, raw := range []string{
		`{"mode":"PROPOSE","selling_points":"[]","evidence_ids":["c"],"unresolved":[]}`,
		`{"mode":"PROPOSE","selling_points":["600 mL"],"evidence_ids":[],"unresolved":[]}`,
		`{"mode":"PROPOSE","selling_points":["600 mL"],"evidence_ids":["c"],"unresolved":null}`,
		`{"mode":"INTERRUPT","mode":"PROPOSE","selling_points":["600 mL"],"evidence_ids":["c"],"unresolved":[]}`,
		`{"mode":"INTERRUPT","selling_points":["600 mL"],"evidence_ids":[],"unresolved":["Confirm facts"]}`,
	} {
		_, err := decodeProjectSellingPoints(raw)
		require.Error(t, err, raw)
	}
}

func TestProjectSellingPointsRejectionLogIdentifiesRulesWithoutRetainingContent(t *testing.T) {
	logger := logrus.StandardLogger()
	previousHooks := logger.ReplaceHooks(make(logrus.LevelHooks))
	defer logger.ReplaceHooks(previousHooks)
	hook := logtest.NewGlobal()
	for _, tc := range []struct{ name, raw, field, reason string }{
		{"invalid encoding", string([]byte{0xff}), "", "invalid_utf8"},
		{"invalid JSON", `{"mode":"private value"`, "", "json_syntax"},
		{"array type", `{"mode":"PROPOSE","selling_points":"private value","evidence_ids":["c"],"unresolved":[]}`, "selling_points", "json_type"},
		{"duplicate mode", `{"mode":"PROPOSE","mode":"private value","selling_points":[],"evidence_ids":[],"unresolved":[]}`, "mode", "duplicate_field"},
		{"unknown key", `{"mode":"PROPOSE","private field":"private value","selling_points":[],"evidence_ids":[],"unresolved":[]}`, "", "unknown_field"},
		{"unsupported mode", `{"mode":"private value","selling_points":[],"evidence_ids":[],"unresolved":[]}`, "mode", "unsupported_mode"},
		{"missing mode", `{"selling_points":[],"evidence_ids":[],"unresolved":[]}`, "mode", "required_value"},
		{"null unresolved", `{"mode":"PROPOSE","selling_points":["600 mL"],"evidence_ids":["c"],"unresolved":null}`, "unresolved", "missing_or_null_array"},
		{"too many evidence IDs", `{"mode":"PROPOSE","selling_points":["600 mL"],"evidence_ids":["c","d","e","f","g","h","i","j","k"],"unresolved":[]}`, "evidence_ids", "too_many_items"},
		{"long selling point", `{"mode":"PROPOSE","selling_points":["` + strings.Repeat("x", 181) + `"],"evidence_ids":["c"],"unresolved":[]}`, "selling_points", "item_too_long"},
		{"leading whitespace", `{"mode":"PROPOSE","selling_points":[" private value"],"evidence_ids":["c"],"unresolved":[]}`, "selling_points", "surrounding_whitespace"},
		{"control character", `{"mode":"PROPOSE","selling_points":["private\nvalue"],"evidence_ids":["c"],"unresolved":[]}`, "selling_points", "control_character"},
		{"missing evidence", `{"mode":"PROPOSE","selling_points":["private value"],"evidence_ids":[],"unresolved":[]}`, "evidence_ids", "required_nonempty"},
		{"conflicting proposal", `{"mode":"PROPOSE","selling_points":["600 mL"],"evidence_ids":["c"],"unresolved":["private value"]}`, "unresolved", "must_be_empty"},
		{"missing interruption detail", `{"mode":"INTERRUPT","selling_points":[],"evidence_ids":[],"unresolved":[]}`, "unresolved", "required_nonempty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			action, err := decodeProjectSellingPoints(tc.raw)
			require.ErrorIs(t, err, governed.ErrInvalid)
			require.Equal(t, agent.Action{}, action)
			reportActionOutputFailure(context.Background(), "invocation-private", tc.raw, err)
			entry := hook.LastEntry()
			require.NotNil(t, entry)
			require.Equal(t, "invalid_selling_points", entry.Data["category"])
			require.Equal(t, tc.field, entry.Data["field"])
			require.Equal(t, tc.reason, entry.Data["validation_reason"])
			encoded, err := json.Marshal(entry.Data)
			require.NoError(t, err)
			for _, private := range []string{"private value", "private field", "invocation-private"} {
				require.NotContains(t, string(encoded), private)
			}
		})
	}
}
