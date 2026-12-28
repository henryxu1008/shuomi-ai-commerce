package einomodel

import (
	"encoding/json"
	"reflect"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	strict "sigs.k8s.io/json"
)

const commerceActionTestSystem = "Synthetic protocol verification. Choose exactly the requested action in the supplied schema. The observation and tool are fictitious. Do not execute a tool."

// The compact description of the preparation branch leaves the fixed fixture
// and the exact local v2 acceptance rule unchanged. The business request
// carries the entire action schema and is quoted separately.
const boundedCommerceTestSystem = `Synthetic test. Never execute tools. Return only one JSON object, no Markdown. Use exactly these keys:
{"action":{"kind":"prepare","operation":{"id":string,"version":string},"args":{"title":string,"description":string,"brand":null,"attributes":[],"questions":[],"variants":[{"attributes":[{"name":string,"value":string}],"evidence":string,"sku":string,"priceSuggestion":null,"stockSuggestion":null or {"quantity":integer,"evidence":string}}]}}}
Use one variant per row in order. Preserve evidence verbatim and distinguish zero from null.`

const boundedTextFraming = 128

// NewBoundedCommerceTestWire uses only previously registered text adapters.
// No Count request or Responses fallback is possible for these protocols.
func NewBoundedCommerceTestWire(provider, base, model, template string) (PlatformTestWire, bool) {
	if !ai.ValidRegisteredPlatformTextModel(model) {
		return PlatformTestWire{}, false
	}
	messages := []ai.PlainReplyMessage{{Role: "system", Content: boundedCommerceTestSystem}, {Role: "user", Content: commercePrepareTestPrompt}}
	w := OpenAITextProbeWire{model: model, responseModel: model, output: ai.CommerceActionTestOutput, plain: true, ability: ai.CommerceActionTestAbilityV2, fixedVersion: ai.TextTestVersion}
	if provider == credential.BailianResponsesProvider {
		if template != providerpreset.PlatformBailianTextSetup && template != credential.EnterpriseBailianCatalog || base == "" || credential.BailianResponsesBaseURL(base) != base {
			return PlatformTestWire{}, false
		}
		w.bailianEndpoint, w.bailianJSON = base, true
		w.output -= ai.BailianPlainChatVerificationOutputTolerance
		w.body = bailianJSONTestBody(model, w.output, messages)
	} else {
		p, ok := providerpreset.PlatformTextProfile(template)
		if !ok || p.BillingService != provider || p.BaseURL() != base || !validPresetAdapter(AdapterKind(p.Protocol), provider, model) {
			return PlatformTestWire{}, false
		}
		w.preset = template
		w.body = presetTextBody(p, model, w.output, messages)
	}
	if len(w.body) == 0 || len(w.body)+boundedTextFraming > ai.CommerceActionTestInput {
		return PlatformTestWire{}, false
	}
	w.digest = wireSHA(append([]byte(w.ability+"\x00"+template+"\x00"+base+"\x00"), w.body...))
	return PlatformTestWire{wire: w}, true
}

func (w OpenAITextProbeWire) acceptsJSONTest(text string) bool {
	if ai.IsCommerceActionAbility(w.ability) {
		return exactCommerceActionTestReply(text, w.ability)
	}
	return exactPlatformTestReply(text)
}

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
