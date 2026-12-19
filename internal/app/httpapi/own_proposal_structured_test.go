package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
	"github.com/stretchr/testify/require"
)

func TestStructuredProposalKeepsCompleteTextTokens(t *testing.T) {
	for _, v := range []string{"ABC-123", "XXX_6789"} {
		notes := strings.Repeat("x", 508) + " " + v
		table := proposalSources(intake.Materials{Notes: notes}, "original", aicapability.IntakeProposalOutputBound)
		suffix := sourcePrefix("original")
		require.Equal(t, v, table.Text["N2"+suffix])
		require.Equal(t, notes, table.Text["N1"+suffix]+table.Text["N2"+suffix])
	}
}

func TestStructuredProposalRestoresOnlyOriginalEvidence(t *testing.T) {
	m := intake.Materials{Notes: "每款 USD 9.90。36–37 库存 34 件，38–39 库存 33 件，40–41 库存 33 件。", Goal: "English", Answers: "盒装", Photos: []string{strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)}, References: []string{strings.Repeat("d", 64)}}
	b, _ := json.Marshal(proposalSources(m, "snapshot-A", aicapability.IntakeProposalOutputBound))
	require.NotContains(t, string(b), m.Photos[0])
	require.NotContains(t, string(b), m.References[0])
	template := `{"title":{"value":"Plush Slippers","sources":["P1@","R1@"],"text":""},"description":null,"brand":null,"attributes":[{"name":"Packaging","suggestion":{"value":"Box","sources":[],"text":"A1@"}}],"variants":[{"attributes":[{"name":"Size","value":"36–37"}],"sources":[],"text":"N1@","sku":"","price":{"amount":9.9,"currency":"USD","text":"N1@"},"stock":{"quantity":34,"text":"N1@"}},{"attributes":[{"name":"Size","value":"38–39"}],"sources":[],"text":"N1@","sku":"","price":{"amount":9.9,"currency":"USD","text":"N1@"},"stock":{"quantity":33,"text":"N1@"}},{"attributes":[{"name":"Size","value":"40–41"}],"sources":[],"text":"N1@","sku":"","price":{"amount":9.9,"currency":"USD","text":"N1@"},"stock":{"quantity":33,"text":"N1@"}}],"photos":[{"id":"P2@","use":"common","variant":0,"reason":"Use existing white background"},{"id":"P1@","use":"common","variant":0,"reason":"Context"},{"id":"P3@","use":"skip","variant":0,"reason":"Repeated angle"}],"questions":[{"value":"Confirm brand","sources":["P1@","R1@"],"text":""}],"gaps":[]}`
	sample := strings.ReplaceAll(template, "@", sourcePrefix("snapshot-A"))
	_, cross := decodeStructuredProposal([]byte(sample), m, "snapshot-B", aicapability.IntakeProposalOutputBound)
	require.Error(t, cross)
	decode := func(s string) (intake.Proposal, error) {
		return decodeStructuredProposal([]byte(s), m, "snapshot-A", aicapability.IntakeProposalOutputBound)
	}
	p, e := decode(sample)
	require.NoError(t, e)
	require.Equal(t, m.Photos[1], p.Photos[0].ID)
	require.Equal(t, []string{m.Photos[0], m.References[0]}, p.Questions[0].Sources)
	require.Nil(t, p.Brand)
	require.Equal(t, m.Answers, p.Attributes["Packaging"].Quote)
	require.Len(t, p.Variants, 3)
	for i, v := range p.Variants {
		require.Equal(t, 9.90, *v.PriceSuggestion.Amount)
		require.Equal(t, []int64{34, 33, 33}[i], *v.StockSuggestion.Quantity)
		require.Equal(t, m.Notes, v.StockSuggestion.Evidence)
	}
	for _, pair := range [][2]string{
		{`"id":"P2@"`, `"id":"R1@"`}, {`"id":"P2@"`, `"id":"P1@"`}, {`"id":"P2@"`, `"id":"P02@"`}, {`"P1@","R1@"`, `"P1@","P1@"`}, {`"P1@","R1@"`, `"P1@","R2@"`}, {`"text":"N1@"`, `"text":"goal"`},
		{`"currency":"USD","text":"N1@"`, `"currency":"USD","text":"R1@"`}, {`"quantity":34,"text":"N1@"`, `"quantity":34,"text":"P1@"`},
		{`"quantity":34`, `"quantity":null`}, {`"quantity":34`, `"quantity":0,"quantity":34`}, {`"amount":9.9`, `"amount":"9.90"`},
		{`"name":"Size","value":"36–37"`, `"name":"Size","value":"36–37"},{"name":"Size","value":"38–39"`},
		{`"brand":null,`, ``}, {`"gaps":[]`, `"gaps":[],"extra":"private text"`},
	} {
		altered := strings.ReplaceAll(strings.Replace(template, pair[0], pair[1], 1), "@", sourcePrefix("snapshot-A"))
		require.NotEqual(t, sample, altered)
		_, err := decode(altered)
		require.ErrorIs(t, err, intake.ErrInvalid, pair[0])
		require.NotContains(t, intake.IssueToken(err), "private text")
	}
}

func TestStructuredProposalUnknownTextReportsSafeField(t *testing.T) {
	m := intake.Materials{Notes: "One pair", Photos: []string{strings.Repeat("a", 64)}}
	table := proposalSources(m, "snapshot", aicapability.IntakeProposalOutputBound)
	bad := map[string]any{"value": "Pair", "text": "private-invalid-id", "sources": table.Photos}
	row := func(text string) any {
		return map[string]any{"attributes": []any{}, "sku": "", "price": nil, "stock": nil, "sources": table.Photos, "text": text}
	}
	for _, tc := range []struct {
		key, field string
		value      any
	}{
		{"title", "title", bad}, {"description", "description", bad}, {"brand", "brand", bad},
		{"attributes", "attributes", []any{map[string]any{"name": "private-attribute", "suggestion": bad}}},
		{"questions", "questions", []any{bad}}, {"gaps", "gaps", []any{bad}},
		{"variants", "rows[1].evidence", []any{row(""), row("private-invalid-id")}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			wire := map[string]any{"title": nil, "brand": nil, "description": nil, "attributes": []any{}, "variants": []any{}, "photos": []any{map[string]any{"id": table.Photos[0], "variant": 0, "use": "common", "reason": "Front"}}, "gaps": []any{}, "questions": []any{}}
			wire[tc.key] = tc.value
			raw, err := json.Marshal(wire)
			require.NoError(t, err)
			_, err = decodeStructuredProposal(raw, m, "snapshot", aicapability.IntakeProposalOutputBound)
			require.ErrorIs(t, err, intake.ErrInvalid)
			token := intake.IssueToken(err)
			require.NotContains(t, token, "private")
			require.Equal(t, &intake.ValidationIssue{Field: tc.field, Code: "source_evidence"}, intake.IssueFromToken(token))
		})
	}
}

func TestIntakeBoundTableKeepsOriginalOrdinalsAndFrozenOutput(t *testing.T) {
	const snapshot = "snapshot-order"
	const baseFormatHash = "22e3ef3cdee5cafbfe513ff358a24a56f69dfd3f3917c7c4d7e05ae8098b45e6"
	require.Equal(t, baseFormatHash, intakeDigest([]byte(aicapability.IntakeProposalFormat())))
	m := intake.Materials{Photos: []string{strings.Repeat("a", 64)}, Notes: strings.Repeat(" ", 512) + "USD 1.00", Answers: strings.Repeat("A", 513)}
	old := proposalSources(m, snapshot, aicapability.IntakeProposalOutputV2)
	newer := proposalSources(m, snapshot, aicapability.IntakeProposalOutputBound)
	require.Len(t, old.Text, 3)
	require.Empty(t, old.Unquoted)
	require.Equal(t, old.Photos, newer.Photos)
	require.Equal(t, map[string]string{"N2" + sourcePrefix(snapshot): "USD 1.00"}, newer.Text)
	require.Equal(t, []string{m.Notes[:512], m.Answers}, newer.Unquoted)
	withWhitespace := intake.Materials{Photos: m.Photos, Notes: "　\n\t"}
	require.Empty(t, proposalSources(withWhitespace, snapshot, aicapability.IntakeProposalOutputBound).Text)
	// No textual proof means null, never a zero value backed by a photo.
	p := aicapability.ModelProfile{PromptVersion: aicapability.IntakeProposalPromptV2, OutputSchemaVersion: aicapability.IntakeProposalOutputBound}
	raw := strings.ReplaceAll(`{"title":null,"description":null,"brand":null,"attributes":[],"variants":[{"attributes":[],"sku":"","price":null,"stock":null,"sources":["P1@"],"text":""}],"photos":[{"id":"P1@","use":"common","variant":0,"reason":"Front"}],"questions":[],"gaps":[]}`, "@", sourcePrefix(snapshot))
	_, err := decodeProposalVersion([]byte(raw), withWhitespace, p, snapshot)
	require.NoError(t, err)
	for _, pair := range [][2]string{{`"price":null`, `"price":{"amount":0,"currency":"USD","text":""}`}, {`"stock":null`, `"stock":{"quantity":0,"text":"P1` + sourcePrefix(snapshot) + `"}`}} {
		_, err = decodeProposalVersion([]byte(strings.Replace(raw, pair[0], pair[1], 1)), withWhitespace, p, snapshot)
		require.ErrorIs(t, err, intake.ErrInvalid)
	}
	p.OutputSchemaVersion = aicapability.IntakeProposalOutput
	_, err = decodeProposalVersion([]byte(raw), withWhitespace, p, snapshot)
	require.ErrorIs(t, err, intake.ErrInvalid)
}

func TestIntakeSourceFeedbackDistinguishesFieldsWithoutEchoingInput(t *testing.T) {
	feedback := func(field string) string {
		return proposalIssueHint(agent.State{Unresolved: []string{intake.IssueToken(intake.ValidationIssue{Field: field, Code: "source_evidence"})}})
	}
	seen := map[string]bool{}
	for _, field := range []string{"candidate", "title", "description", "brand", "attributes", "questions", "gaps", "rows[0].evidence", "rows[1].evidence"} {
		hint := feedback(field)
		require.NotEmpty(t, hint)
		require.NotContains(t, hint, field)
		require.False(t, seen[hint], field)
		seen[hint] = true
	}
	require.NotContains(t, feedback("private-attribute"), "private-attribute")
}

func TestSceneRequiresExistingCommonPhoto(t *testing.T) {
	m := intake.Materials{Photos: []string{strings.Repeat("a", 64), strings.Repeat("b", 64)}, References: []string{strings.Repeat("c", 64)}}
	source := sourcePrefix("source")
	legacy := `{"photos":[{"id":"` + m.Photos[0] + `","use":"common","reason":"main"},{"id":"` + m.Photos[1] + `","use":"skip","reason":"blur"}]}`
	_, e := intake.DecodeProposal([]byte(legacy), m)
	require.NoError(t, e)
	_, e = intake.DecodeProposal([]byte(strings.TrimSuffix(legacy, "}")+`,"scene":null}`), m)
	require.Error(t, e)
	wire := `{"title":null,"description":null,"brand":null,"attributes":[],"variants":[],"photos":[{"id":"P1@","use":"common","reason":"front","variant":0},{"id":"P2@","use":"skip","reason":"blur","variant":0}],"questions":[],"gaps":[],"scene":{"value":"Show in use","id":"P1@"}}`
	decode := func(w string) (intake.Proposal, error) {
		return decodeStructuredProposal([]byte(strings.ReplaceAll(w, "@", source)), m, "source", "own-product-intake-proposal-v2-sources-2")
	}
	p, err := decode(wire)
	require.NoError(t, err)
	encoded, _ := json.Marshal(p)
	require.Contains(t, string(encoded), `"scene":{"value":"Show in use","id":"`+m.Photos[0]+`"}`)
	for _, id := range []string{"P2@", "P8@", "R1@", "P1-other"} {
		_, err = decode(strings.Replace(wire, `"id":"P1@"}}`, `"id":"`+id+`"}}`, 1))
		require.Error(t, err)
	}
	_, err = decode(strings.Replace(wire, `{"value":"Show in use","id":"P1@"}`, "null", 1))
	require.NoError(t, err)
	_, err = decodeStructuredProposal([]byte(strings.ReplaceAll(wire, "@", source)), m, "source", aicapability.IntakeProposalOutputBound)
	require.Error(t, err)
}

func TestSceneReviewSeparateFromMainPhoto(t *testing.T) {
	m := intake.Materials{Photos: []string{strings.Repeat("a", 64), strings.Repeat("b", 64)}, References: []string{strings.Repeat("c", 64)}}
	wire := `{"title":null,"description":null,"brand":null,"attributes":[],"variants":[],"photos":[{"id":"P1@","use":"common","reason":"front","variant":0},{"id":"P2@","use":"skip","reason":"blur","variant":0}],"questions":[],"gaps":[],"sceneReview":{"decision":"recommend","value":"仅有正面图，卧室能展示使用环境","id":"P1@"}}`
	decode := func(raw string) (intake.Proposal, error) {
		return decodeProposalVersion([]byte(strings.ReplaceAll(raw, "@", sourcePrefix("new"))), m, aicapability.ModelProfile{PromptVersion: aicapability.IntakeProposalPromptV2, OutputSchemaVersion: "own-product-intake-proposal-v2-sources-3"}, "new")
	}
	original, err := decode(wire)
	require.NoError(t, err)
	require.NotNil(t, original.Scene)
	require.Equal(t, m.Photos[0], original.Scene.ID)
	for _, decision := range []string{"covered", "unnecessary", "unsure", "photograph"} {
		p, err := decode(strings.Replace(wire, "recommend", decision, 1))
		require.NoError(t, err)
		require.Nil(t, p.Scene)
		data, _ := json.Marshal(p)
		require.Contains(t, string(data), `"decision":"`+decision+`"`)
		require.Contains(t, string(data), "仅有正面图")
	}
	for _, mod := range [][2]string{
		{"recommend", "other"}, {`"id":"P1@"}}`, `"id":"P2@"}}`}, {`"id":"P1@"}}`, `"id":"R1@"}}`}, {`"id":"P1@"}}`, `"id":"P1-foreign"}}`},
		{"仅有正面图，卧室能展示使用环境", " "}, {`"sceneReview"`, `"scene":null,"sceneReview"`},
		{`"sceneReview"`, `"scene"`},
	} {
		_, err := decode(strings.Replace(wire, mod[0], mod[1], 1))
		require.Error(t, err)
	}
	for _, ending := range []string{`}`, `,"sceneReview":null}`, `,"scene":null}`} {
		_, err := decode(strings.Split(wire, `,"sceneReview"`)[0] + ending)
		require.Error(t, err)
	}
	_, err = decodeStructuredProposal([]byte(strings.ReplaceAll(wire, "@", sourcePrefix("new"))), m, "new", aicapability.IntakeProposalOutputScene)
	require.Error(t, err)
	_, err = intake.DecodeProposal([]byte(`{"photos":[{"id":"`+m.Photos[0]+`","use":"common","reason":"main"},{"id":"`+m.Photos[1]+`","use":"skip","reason":"blur"}],"sceneReview":null}`), m)
	require.Error(t, err)
}

func TestGalleryReferencesOnePrimaryFromValidatedEvidence(t *testing.T) {
	m := intake.Materials{Photos: []string{strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)}}
	wire := `{"title":null,"description":null,"brand":null,"attributes":[],"variants":[],"photos":[{"id":"P2@","use":"common","reason":"in use","variant":0},{"id":"P4@","use":"skip","reason":"blur","variant":0},{"id":"P3@","use":"common","reason":"weave","variant":0},{"id":"P1@","use":"common","reason":"front","variant":0}],"questions":[],"gaps":[],"sceneReview":{"decision":"covered","value":"in use","id":"P2@"}`
	shown := map[string]any{}
	for _, name := range []string{"structure", "detail_closeup", "product_overview", "key_benefits"} {
		shown[name] = map[string]string{"id": "P3@", "decision": "covered", "value": "visible"}
	}
	raw := func(id, action string) []byte {
		shown["product_identity"] = map[string]string{"id": id, "decision": action, "value": "clear"}
		data, err := json.Marshal(shown)
		require.NoError(t, err)
		return []byte(strings.ReplaceAll(wire+`,"gallery":`+string(data)+"}", "@", sourcePrefix("new")))
	}
	hash := strings.Repeat("f", 64)
	decode := func(payload []byte, policy string) (intake.Proposal, error) {
		return decodeProposalVersion(payload, m, aicapability.ModelProfile{RoutingPolicyVersion: policy, PromptVersion: aicapability.IntakeProposalPromptV2, OutputSchemaVersion: aicapability.IntakeProposalOutputGallery}, "new")
	}
	current := "gallery-evidence-v2-" + hash
	body := raw("P1@", "covered")
	frozen, err := decode(body, hash)
	require.NoError(t, err)
	for _, v := range []string{galleryDetailPolicy + hash, hash} {
		prior, e := decode(body, v)
		require.NoError(t, e)
		require.Equal(t, frozen, prior)
	}
	p, err := decode(body, current)
	require.NoError(t, err)
	require.Equal(t, []intake.PhotoChoice{frozen.Photos[3], frozen.Photos[1], frozen.Photos[0], frozen.Photos[2]}, p.Photos)
	require.Equal(t, p.Photos[0].ID, p.Gallery["product_identity"].ID)
	require.Equal(t, m.Photos[2], p.Gallery["detail_closeup"].ID)
	require.Equal(t, m.Photos[1], p.SceneReview.ID)
	require.NoError(t, p.Validate(m))
	reopened, e := decode(body, current)
	require.NoError(t, e)
	require.Equal(t, p, reopened)
	for _, action := range []string{"recommend", "unsure", "unnecessary", "photograph"} {
		other, e := decode(raw("P1@", action), current)
		require.NoError(t, e)
		require.Equal(t, frozen.Photos, other.Photos)
	}
	for _, id := range []string{"P4@", "P5@", "P1-foreign"} {
		_, e := decode(raw(id, "covered"), current)
		require.Error(t, e)
	}
}

func TestGalleryReferencesOnlyCurrentCommonOriginals(t *testing.T) {
	m := intake.Materials{Photos: []string{strings.Repeat("a", 64), strings.Repeat("b", 64)}, References: []string{strings.Repeat("c", 64)}}
	wire := `{"title":null,"description":null,"brand":null,"attributes":[],"variants":[],"photos":[{"id":"P1@","use":"common","reason":"front","variant":0},{"id":"P2@","use":"skip","reason":"blur","variant":0}],"questions":[],"gaps":[],"sceneReview":{"decision":"recommend","value":"仅有正面图，卧室能展示使用环境","id":"P1@"}}`
	decode := func(raw string) (intake.Proposal, error) {
		return decodeProposalVersion([]byte(strings.ReplaceAll(raw, "@", sourcePrefix("new"))), m, aicapability.ModelProfile{PromptVersion: aicapability.IntakeProposalPromptV2, OutputSchemaVersion: "own-product-intake-proposal-v2-sources-4"}, "new")
	}

	_, err := decode(wire)
	require.Error(t, err)
	shots := map[string]any{}
	for _, name := range []string{"product_identity", "structure", "detail_closeup", "product_overview", "key_benefits"} {
		shots[name] = map[string]string{"id": "P1@", "decision": "covered", "value": "清晰"}
	}
	shots["detail_closeup"] = map[string]string{"id": "P1@", "decision": "recommend", "value": "放大织纹"}
	data, _ := json.Marshal(shots)
	wire = strings.TrimSuffix(wire, "}") + `,"gallery":` + string(data) + "}"
	p, err := decode(wire)
	require.NoError(t, err)
	require.Equal(t, m.Photos[0], p.Gallery["detail_closeup"].ID)
	for _, id := range []string{"P2@", "R1@", "P1-foreign"} {
		_, err = decode(strings.Replace(wire, `"id":"P1@","value":"放大织纹"`, `"id":"`+id+`","value":"放大织纹"`, 1))
		require.Error(t, err)
	}
}

func TestRequestedGalleryExpansionBindsUserTextAndCommonImages(t *testing.T) {
	m := intake.Materials{Notes: "库存 18", Answers: "扩充到 3 张，暖色家居风", Photos: []string{strings.Repeat("a", 64), strings.Repeat("b", 64)}, References: []string{strings.Repeat("c", 64)}}
	profile := aicapability.ModelProfile{PromptVersion: aicapability.IntakeProposalPromptV2, OutputSchemaVersion: "own-product-intake-proposal-v2-sources-5", RoutingPolicyVersion: "gallery-expand-v1-" + strings.Repeat("f", 64)}
	shots := map[string]any{}
	for _, r := range []string{"product_identity", "structure", "detail_closeup", "product_overview", "key_benefits"} {
		shots[r] = map[string]string{"id": "P1@", "value": "已覆盖", "decision": "covered"}
	}
	b, _ := json.Marshal(shots)
	decode := func(exp string) (intake.Proposal, error) {
		wire := `{"title":null,"description":null,"brand":null,"attributes":[],"variants":[],"photos":[{"id":"P1@","use":"common","reason":"front","variant":0},{"id":"P2@","use":"skip","reason":"blur","variant":0}],"questions":[],"gaps":[],"sceneReview":{"decision":"covered","id":"P1@","value":"实景"},"gallery":` + string(b) + `,"expansion":` + exp + `}`
		return decodeProposalVersion([]byte(strings.ReplaceAll(wire, "@", sourcePrefix("new"))), m, profile, "new")
	}
	exp := `{"total":3,"style":"暖色家居风","text":"A1@","styleText":"A1@","frames":[{"purpose":"usage_scene","id":"P1@","value":"靠窗摆放"},{"purpose":"usage_scene","id":"P1@","value":"床头摆放"}]}`
	p, err := decode(exp)
	require.NoError(t, err)
	raw, _ := json.Marshal(p)
	require.Contains(t, string(raw), "床头摆放")
	require.NotContains(t, string(raw), "P1-")
	_, err = decode("null")
	require.NoError(t, err)
	for _, repl := range [][2]string{{"P1@", "P2@"}, {"P1@", "R1@"}, {"3", "4"}, {"暖色", "冷色"}, {"A1@", "N1@"}, {"靠窗", "床头"}, {"usage_scene", "custom"}} {
		_, err = decode(strings.Replace(exp, repl[0], repl[1], 1))
		require.Error(t, err, repl)
	}
	for _, bad := range []string{"售价 3.50，暖色家居风", "目标 3.4，暖色家居风", "-3，暖色家居风", "SKU-3，暖色家居风"} {
		m.Answers = bad
		_, err = decode(exp)
		require.Error(t, err, bad)
	}
	m.Notes = "扩充到三张"
	m.Answers = "暖色家居风"
	_, err = decode(strings.Replace(exp, `"text":"A1@"`, `"text":"N1@"`, 1))
	require.NoError(t, err)
	m.Notes, m.Answers = m.Answers, m.Notes
	_, err = decode(strings.Replace(exp, `"styleText":"A1@"`, `"styleText":"N1@"`, 1))
	require.NoError(t, err)
	m.Answers = "扩充到 13 张，暖色家居风"
	_, err = decode(exp)
	require.Error(t, err)
}
