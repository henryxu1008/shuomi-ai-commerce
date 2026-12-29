package einomodel

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"sync"

	openaimodel "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/santhosh-tekuri/jsonschema/v6"
	sigjson "sigs.k8s.io/json"
)

const OwnedDecisionPolicy = aicapability.OwnedDecisionPolicy

type decisionContract struct {
	format          string
	responsesFormat string
	schema          *jsonschema.Schema
	recommendation  string
}

// The two stages are private to this adapter version. Compile the same document
// that the SDK serializes, without resolving any remote resources.
var decisionContracts = sync.OnceValues(func() (map[aicapability.Operation][2]decisionContract, error) {
	out := map[aicapability.Operation][2]decisionContract{}
	for _, op := range []aicapability.Operation{aicapability.OperationProductSelectionDecision, aicapability.OperationProductResearchDecision} {
		var pair [2]decisionContract
		for n := range pair {
			c, err := compileDecision(op, n == 1)
			if err != nil {
				return nil, err
			}
			pair[n] = c
		}
		out[op] = pair
	}
	return out, nil
})

func compileDecision(op aicapability.Operation, observed bool) (decisionContract, error) {
	type doc = map[string]any
	object := func(fields doc) doc {
		return doc{"type": "object", "properties": fields, "required": slices.Sorted(maps.Keys(fields)), "additionalProperties": false}
	}
	enum := func(values ...string) doc { return doc{"type": "string", "enum": values} }
	array := func(item doc) doc { return doc{"type": "array", "items": item} }
	str := doc{"type": "string"}
	stringArray := array(str)
	name, tool, kind, id, rec := "selection", agentconfig.SelectionInspectToolRef(), agentconfig.SelectionProposalKind, "itemId", "recommendedItemId"
	research := op == aicapability.OperationProductResearchDecision
	if research {
		name, tool, kind, id, rec = "research", agentconfig.ResearchInspectToolRef(), agentconfig.ResearchProposalKind, "candidateId", "recommendedCandidateId"
	}
	interrupt := object(doc{"Kind": enum("interrupt"), "Unresolved": stringArray})
	var branch doc
	if !observed {
		name += "_inspect_v1"
		branch = object(doc{"Kind": enum("tool"), "Tool": object(doc{"ID": enum(tool.ID), "Version": enum(tool.Version)}), "Unresolved": stringArray})
	} else {
		name += "_proposal_v1"
		assessment := doc{id: str, "advice": str, "evidenceIds": stringArray}
		payload := doc{"overview": str, rec: doc{"type": []string{"string", "null"}, "description": "Use the exact selected ID, or null for no recommendation."}}
		if research {
			assessment["recommendation"] = enum("TEST_CANDIDATE", "RESEARCH_MORE", "NOT_RECOMMENDED")
			payload["overviewEvidenceIds"] = stringArray
		}
		payload["assessments"] = array(object(assessment))
		branch = object(doc{"Kind": enum("propose"), "DomainProposal": object(doc{"Kind": enum(kind), "Payload": object(payload)}), "Unresolved": stringArray})
	}
	root := object(doc{"action": doc{"description": "Put the single requested Action here. Use [] for no unresolved facts.", "anyOf": []doc{branch, interrupt}}})
	raw, err := json.Marshal(doc{"type": "json_schema", "json_schema": doc{"name": name, "strict": true, "schema": root}})
	if err != nil {
		return decisionContract{}, err
	}
	var sdk openaimodel.ChatCompletionResponseFormat
	if err = json.Unmarshal(raw, &sdk); err != nil {
		return decisionContract{}, err
	}
	wire, err := json.Marshal(sdk)
	if err != nil {
		return decisionContract{}, err
	}
	// Fail closed if the installed codec drops a constraint or injects fields.
	var encoded doc
	if err = json.Unmarshal(wire, &encoded); err != nil {
		return decisionContract{}, err
	}
	canonical, err := json.Marshal(encoded)
	if err != nil || !bytes.Equal(raw, canonical) {
		return decisionContract{}, ErrInvalid
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	const location = "urn:shuomi:owned-decision"
	if err = compiler.AddResource(location, encoded["json_schema"].(doc)["schema"]); err != nil {
		return decisionContract{}, err
	}
	schema, err := compiler.Compile(location)
	if err != nil {
		return decisionContract{}, err
	}
	// Responses flattens the chat-completions json_schema object into text.format.
	spec := encoded["json_schema"].(doc)
	spec["type"] = "json_schema"
	responses, err := json.Marshal(doc{"format": spec})
	return decisionContract{format: string(wire), responsesFormat: string(responses), schema: schema, recommendation: rec}, err
}

// SupportsSharedDecision requires both exact stages and the approved wire adapter.
// Simple JSON object output is not a strict decision protocol.
func SupportsSharedDecision(p aicapability.ModelProfile, op aicapability.Operation) bool {
	if !p.IsSharedDecision(op) {
		return false
	}
	contracts, err := decisionContracts()
	pair, ok := contracts[op]
	return err == nil && ok && pair[0].schema != nil && pair[1].schema != nil
}

func (c GuardConfig) validSharedDecision() bool {
	if !(c.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy && c.Adapter == AdapterOpenAICompatible && c.ProviderID == "bailian" ||
		c.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy && c.Adapter == AdapterOpenAIResponses && c.ProviderID == "openai") {
		return false
	}
	_, ok := matchDecision(c.operation, c.decisionFormat)
	return ok && c.plainMessages == nil && c.responsesInput != nil && c.responsesInput.System != "" && c.responsesInput.Prompt != "" &&
		!c.countedCommerceStream && !c.longCommerceReply && !c.explicitNoCache && c.commerceSchema == "" && c.boundedCommerceInput == 0 && !c.directSettlement
}

func OwnedDecisionFormat(op aicapability.Operation, observed bool) (string, error) {
	contracts, err := decisionContracts()
	pair, ok := contracts[op]
	if err != nil || !ok {
		return "", ErrInvalid
	}
	if observed {
		return pair[1].format, nil
	}
	return pair[0].format, nil
}

func matchDecision(op aicapability.Operation, format string) (decisionContract, bool) {
	if format != "" {
		contracts, err := decisionContracts()
		if err == nil {
			for _, c := range contracts[op] {
				if c.format == format {
					return c, true
				}
			}
		}
	}
	return decisionContract{}, false
}

// Decode only after checking the full closed provider DTO, including duplicates.
// A nullable recommendation maps to the original optional, omitted field.
func UnwrapDecision(op aicapability.Operation, format, raw string) (string, error) {
	c, ok := matchDecision(op, format)
	if !ok {
		return "", ErrInvalid
	}
	var dto map[string]any
	strict, err := sigjson.UnmarshalStrict([]byte(raw), &dto)
	if err != nil || len(strict) != 0 || c.schema.Validate(dto) != nil {
		return "", ErrInvalid
	}
	action := dto["action"].(map[string]any)
	if action["Kind"] == "propose" {
		payload := action["DomainProposal"].(map[string]any)["Payload"].(map[string]any)
		switch payload[c.recommendation] {
		case "":
			return "", ErrInvalid
		case nil:
			delete(payload, c.recommendation)
		}
	}
	wire, err := json.Marshal(action)
	return string(wire), err
}

func validDecisionCompletion(raw []byte) bool {
	var response struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Refusal json.RawMessage `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
	}
	if !decodeOfficialUsage(raw, &response) || len(response.Choices) != 1 {
		return false
	}
	choice := response.Choices[0]
	return choice.Finish == "stop" && (choice.Message.Refusal == nil || string(choice.Message.Refusal) == "null")
}
