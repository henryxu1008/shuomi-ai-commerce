package einomodel

import (
	"encoding/json"
	"reflect"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	strict "sigs.k8s.io/json"
)

const commerceActionTestSystem = "Synthetic protocol verification. Choose exactly the requested action in the supplied schema. The observation and tool are fictitious. Do not execute a tool."
const commerceActionTestPrompt = `{"tools":[{"id":"fixture.read","version":"v1"}],"observations":[{"callId":"fixture-observation","refs":["r1"]}],"goal":"Select fixture.read v1 with from.callId fixture-observation and refs containing exactly r1."}`
const commerceActionTestExpected = `{"action":{"kind":"tool","tool":{"id":"fixture.read","version":"v1"},"from":{"callId":"fixture-observation","refs":["r1"]}}}`

const commercePrepareTestPrompt = `{"goal":"Return exactly a synthetic preparation for collection.create_own_product v1.0.0: title Fixture bin, empty description, null brand, empty attributes and questions. Two variants: attribute Color Red, evidence Red R stock 0, sku R, null price, stock quantity 0 evidence stock 0; Color Blue, evidence Blue B, sku B, null price and stock. Preserve both explicit rows."}`
const commercePrepareTestExpected = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture bin","description":"","brand":null,"attributes":[],"questions":[],"variants":[{"attributes":[{"name":"Color","value":"Red"}],"evidence":"Red R stock 0","sku":"R","priceSuggestion":null,"stockSuggestion":{"quantity":0,"evidence":"stock 0"}},{"attributes":[{"name":"Color","value":"Blue"}],"evidence":"Blue B","sku":"B","priceSuggestion":null,"stockSuggestion":null}]}}}`

// The same strict Responses request builder as the business runtime, with
// fixed synthetic content and a separately bounded test. No tool is invoked.
func NewOwnedCommerceActionTestWire(base, model, snapshot string) (PlatformTestWire, bool) {
	return NewOwnedCommerceProtocolTestWire(base, model, snapshot, ai.CommerceActionTestAbility)
}

func NewOwnedCommerceProtocolTestWire(base, model, snapshot, ability string) (PlatformTestWire, bool) {

	protocol, ok := ai.CommerceProtocolForAbility(ability)
	if !ok || base != credential.OfficialOpenAIBaseURL || !ai.ValidRegisteredPlatformTextModel(model) || !ai.ValidRegisteredPlatformTextModel(snapshot) {
		return PlatformTestWire{}, false
	}
	prompt := commerceActionTestPrompt
	if protocol.Schema == ai.CommerceDecisionSchemaV2 {
		prompt = commercePrepareTestPrompt
	}
	request := responsesTextRequest(ComponentConfig{Adapter: AdapterOpenAIResponses, AdapterPolicyVersion: ai.PlatformOpenAITextPolicy, ModelID: model, MaximumOutputTokens: ai.CommerceActionTestOutput, commerceDecision: true, commerceSchema: protocol.Schema}, commerceActionTestSystem, prompt)
	body, err := request.MarshalJSON()
	if err != nil || len(body) > 8192 {
		return PlatformTestWire{}, false
	}
	// The official input count sees every input-bearing field including the
	// exact strict schema. Strip only the generation-only policy fields.
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return PlatformTestWire{}, false
	}
	count := map[string]json.RawMessage{}
	for _, field := range []string{"model", "instructions", "input", "text"} {
		if len(fields[field]) == 0 {
			return PlatformTestWire{}, false
		}
		count[field] = fields[field]
	}
	countBody, err := json.Marshal(count)
	if err != nil {
		return PlatformTestWire{}, false
	}
	return PlatformTestWire{wire: OpenAITextProbeWire{model: model, responseModel: snapshot, output: ai.CommerceActionTestOutput, ability: protocol.Ability, body: body, countBody: countBody, digest: wireSHA(body), fixedVersion: ai.TextTestVersion}}, true
}

func exactCommerceActionTestReply(raw, ability string) bool {
	p, ok := ai.CommerceProtocolForAbility(ability)
	if !ok {
		return false
	}
	expectedReply := commerceActionTestExpected
	if p.Schema == ai.CommerceDecisionSchemaV2 {
		expectedReply = commercePrepareTestExpected
	}
	var got, expected map[string]any
	issues, err := strict.UnmarshalStrict([]byte(raw), &got, strict.DisallowDuplicateFields)
	expectedIssues, expectedErr := strict.UnmarshalStrict([]byte(expectedReply), &expected, strict.DisallowDuplicateFields)
	return err == nil && len(issues) == 0 && expectedErr == nil && len(expectedIssues) == 0 && reflect.DeepEqual(got, expected)
}
