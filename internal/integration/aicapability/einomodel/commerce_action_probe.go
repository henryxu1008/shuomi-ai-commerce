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

// The same strict Responses request builder as the business runtime, with
// fixed synthetic content and a separately bounded test. No tool is invoked.
func NewOwnedCommerceActionTestWire(base, model, snapshot string) (PlatformTestWire, bool) {
	if base != credential.OfficialOpenAIBaseURL || !ai.ValidRegisteredPlatformTextModel(model) || !ai.ValidRegisteredPlatformTextModel(snapshot) {
		return PlatformTestWire{}, false
	}
	request := responsesTextRequest(ComponentConfig{Adapter: AdapterOpenAIResponses, AdapterPolicyVersion: ai.PlatformOpenAITextPolicy, ModelID: model, MaximumOutputTokens: ai.CommerceActionTestOutput, commerceDecision: true}, commerceActionTestSystem, commerceActionTestPrompt)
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
	return PlatformTestWire{wire: OpenAITextProbeWire{model: model, responseModel: snapshot, output: ai.CommerceActionTestOutput, ability: ai.CommerceActionTestAbility, body: body, countBody: countBody, digest: wireSHA(body), fixedVersion: ai.TextTestVersion}}, true
}

func exactCommerceActionTestReply(raw string) bool {
	var got, expected map[string]any
	issues, err := strict.UnmarshalStrict([]byte(raw), &got, strict.DisallowDuplicateFields)
	return err == nil && len(issues) == 0 && json.Unmarshal([]byte(commerceActionTestExpected), &expected) == nil && reflect.DeepEqual(got, expected)
}
