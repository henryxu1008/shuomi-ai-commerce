package aicapability

// CommerceProtocol describes the exact versioned action contract. New capabilities
// evolve the common contract instead of model-specific adapters or prompt JSON.
type CommerceProtocol struct {
	Schema, Prompt, Format, Ability, TestPolicy string
}

const (
	CommerceDecisionSchemaV2        = "commerce-goal-action-envelope-v2"
	CommerceDecisionPromptV2        = "commerce-goal-decision-v2"
	CommerceActionTestAbilityV2     = "commerce-action-v2"
	OwnedCommerceActionTestPolicyV2 = "enterprise-commerce-action-test-v2"
	CommerceDecisionFormatV2        = `{"format":{"type":"json_schema","name":"commerce_action_v2","strict":true,"schema":{"type":"object","properties":{"action":{"anyOf":[{"type":"object","properties":{"kind":{"type":"string","enum":["tool"]},"tool":{"type":"object","properties":{"id":{"type":"string"},"version":{"type":"string"}},"required":["id","version"],"additionalProperties":false},"from":{"anyOf":[{"type":"object","properties":{"callId":{"type":"string"},"refs":{"type":"array","items":{"type":"string"}}},"required":["callId","refs"],"additionalProperties":false},{"type":"null"}]}},"required":["kind","tool","from"],"additionalProperties":false},{"type":"object","properties":{"kind":{"type":"string","enum":["propose"]},"text":{"type":"string"},"sources":{"type":"array","items":{"type":"object","properties":{"callId":{"type":"string"},"refs":{"type":"array","items":{"type":"string"}}},"required":["callId","refs"],"additionalProperties":false}}},"required":["kind","text","sources"],"additionalProperties":false},{"type":"object","properties":{"kind":{"type":"string","enum":["interrupt"]},"reason":{"type":"string"}},"required":["kind","reason"],"additionalProperties":false},{"type":"object","properties":{"kind":{"type":"string","enum":["prepare"]},"operation":{"type":"object","properties":{"id":{"type":"string","enum":["collection.create_own_product"]},"version":{"type":"string","enum":["v1.0.0"]}},"required":["id","version"],"additionalProperties":false},"args":{"type":"object","properties":{"title":{"type":"string"},"description":{"type":"string"},"brand":{"anyOf":[{"type":"object","properties":{"value":{"type":"string"},"evidence":{"type":"string"}},"required":["value","evidence"],"additionalProperties":false},{"type":"null"}]},"attributes":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"},"value":{"type":"string"},"evidence":{"type":"string"}},"required":["name","value","evidence"],"additionalProperties":false}},"variant":{"anyOf":[{"type":"object","properties":{"attributes":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"},"value":{"type":"string"}},"required":["name","value"],"additionalProperties":false}},"evidence":{"type":"string"},"sku":{"type":"string"},"priceSuggestion":{"anyOf":[{"type":"object","properties":{"amount":{"type":"number"},"currency":{"type":"string"},"evidence":{"type":"string"}},"required":["amount","currency","evidence"],"additionalProperties":false},{"type":"null"}]},"stockSuggestion":{"anyOf":[{"type":"object","properties":{"quantity":{"type":"integer"},"evidence":{"type":"string"}},"required":["quantity","evidence"],"additionalProperties":false},{"type":"null"}]}},"required":["attributes","evidence","sku","priceSuggestion","stockSuggestion"],"additionalProperties":false},{"type":"null"}]},"questions":{"type":"array","items":{"type":"string"}}},"required":["title","description","brand","attributes","variant","questions"],"additionalProperties":false}},"required":["kind","operation","args"],"additionalProperties":false}]}},"required":["action"],"additionalProperties":false}}}`
)

func CommerceProtocolForSchema(schema string) (CommerceProtocol, bool) {
	switch schema {
	case CommerceDecisionSchema:
		return CommerceProtocol{CommerceDecisionSchema, CommerceDecisionPrompt, CommerceDecisionFormat, CommerceActionTestAbility, OwnedCommerceActionTestPolicy}, true
	case CommerceDecisionSchemaV2:
		return CommerceProtocol{CommerceDecisionSchemaV2, CommerceDecisionPromptV2, CommerceDecisionFormatV2, CommerceActionTestAbilityV2, OwnedCommerceActionTestPolicyV2}, true
	default:
		return CommerceProtocol{}, false
	}
}

func CommerceProtocolForAbility(ability string) (CommerceProtocol, bool) {
	switch ability {
	case CommerceActionTestAbility:
		return CommerceProtocolForSchema(CommerceDecisionSchema)
	case CommerceActionTestAbilityV2:
		return CommerceProtocolForSchema(CommerceDecisionSchemaV2)
	default:
		return CommerceProtocol{}, false
	}
}

func IsCommerceActionAbility(ability string) bool {
	_, ok := CommerceProtocolForAbility(ability)
	return ok
}

func CommerceProtocolMatches(schema, prompt string) bool {
	protocol, ok := CommerceProtocolForSchema(schema)
	return ok && protocol.Prompt == prompt
}

func IsCommerceProtocolClaim(schema, prompt string) bool {
	_, ok := CommerceProtocolForSchema(schema)
	return ok || prompt == CommerceDecisionPrompt || prompt == CommerceDecisionPromptV2
}

// Empty is reserved for the historical v1 evidence that had no explicit
// version field. It is never a v2 qualification.
func CommerceEvidenceSchema(schema string) string {
	if schema == "" {
		return CommerceDecisionSchema
	}
	return schema
}
