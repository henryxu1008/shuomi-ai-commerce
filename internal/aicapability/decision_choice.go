package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

const CapabilityDecision Capability = "decision"

const (
	StoreRouteDecisionAdapter       = "openai-decisions"
	StoreRouteDecisionPromptVersion = "ai-workbench-store-choice-v1"
	StoreRouteDecisionSchemaVersion = "ai-workbench-store-choice-result-v1"
)

// DecisionChoiceUsageV1 counts ordinary input, cache reads and 30-minute cache
// writes as disjoint parts of input. Observed output tokens have zero price.
const DecisionChoiceUsageV1 = "decision-choice-cache-30m-v1"

const (
	BailianSystemOneChoiceAdapter = "bailian-systemone"
	BailianSystemOneChoiceModel   = "decision-model"
	BailianSystemOneChoiceUsageV1 = "bailian-systemone-input-v1"
	BailianSystemOneMaxInput      = 268288
)

var ErrDecisionChoice = errors.New("invalid decision choice")
var ErrDecisionRefused = errors.New("decision choice refused")

type DecisionChoiceRequest struct {
	Input        string
	Name         string
	Instructions string
	Options      []string
}

type DecisionChoiceAnswer struct {
	Name  string
	Value string
}

// DecisionChoiceIdentity is a pure preparation input. Its snapshot comes from
// the route owner. Preparing or hashing it does not grant provider access.
type DecisionChoiceIdentity struct {
	OrganizationID string
	ActorID        string
	MemberID       string
	InvocationID   string
	Capability     Capability
	Operation      Operation
	Profile        ModelProfile
	Request        DecisionChoiceRequest
}

func (i DecisionChoiceIdentity) InputDigest(method, endpoint string, body []byte) (string, error) {
	if !validTextFact(i.OrganizationID, 128) || !validTextFact(i.ActorID, 128) ||
		!validTextFact(i.MemberID, 128) || !validTextFact(i.InvocationID, 128) ||
		i.Capability != CapabilityDecision || !validTextFact(string(i.Operation), 128) ||
		!validTextFact(i.Profile.ModelID, 128) || !validTextFact(i.Profile.AdapterKind, 128) ||
		!validTextFact(i.Profile.AdapterPolicyVersion, 128) || !validTextFact(i.Profile.PromptVersion, 128) ||
		!validTextFact(i.Profile.OutputSchemaVersion, 128) || !validTextFact(i.Profile.UsageMappingVersion, 128) ||
		method == "" || endpoint == "" || len(body) == 0 || !i.Request.valid() {
		return "", ErrDecisionChoice
	}
	// Hash the actual serialized request as well as the non-secret model snapshot
	// and commercial identity. The resulting digest is the only value persisted.
	raw, err := json.Marshal(struct {
		Identity DecisionChoiceIdentity
		Method   string
		Endpoint string
		WireHash [sha256.Size]byte
	}{i, method, endpoint, sha256.Sum256(body)})
	if err != nil {
		return "", ErrDecisionChoice
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (r DecisionChoiceRequest) valid() bool {
	if strings.TrimSpace(r.Input) == "" || !utf8.ValidString(r.Input) ||
		!validTextFact(r.Name, 128) || strings.TrimSpace(r.Instructions) == "" ||
		!utf8.ValidString(r.Instructions) || len(r.Options) < 2 {
		return false
	}
	seen := make(map[string]struct{}, len(r.Options))
	for _, value := range r.Options {
		if _, repeated := seen[value]; repeated || !validTextFact(value, 128) {
			return false
		}
		seen[value] = struct{}{}
	}
	return true
}
