package einomodel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	strict "sigs.k8s.io/json"
)

const OpenAISolCountModel = "gpt-6.2-sol"
const OpenAISolCountEndpoint = credential.OfficialOpenAIBaseURL + "/responses/input_tokens"

var (
	ErrOpenAISolCountWire  = errors.New("unknown Sol counting wire or envelope")
	ErrOpenAISolCountLimit = errors.New("Sol input exceeds the approved local preflight limit")
)

// OpenAISolCountWire carries only fixed synthetic bytes and their paired
// create-wire identity. It contains no credential, authority, or billing proof.
type OpenAISolCountWire struct {
	Endpoint            string
	Body                []byte
	CountSHA, CreateSHA string
}

func BuildOpenAISolCountWire() (OpenAISolCountWire, error) {
	create, ok := NewOpenAITextProbeWire(OpenAISolCountModel, aicapability.OpenAITextProbeMaximumOutput)
	if !ok {
		return OpenAISolCountWire{}, ErrOpenAISolCountWire
	}
	return projectOpenAISolCountWire(create.body, create.Digest())
}

func projectOpenAISolCountWire(raw []byte, createSHA string) (OpenAISolCountWire, error) {
	return projectFixedResponseCount(raw, createSHA, OpenAISolCountModel, openAITextProbeInstruction)
}

func projectFixedResponseCount(raw []byte, createSHA, model, instruction string) (OpenAISolCountWire, error) {
	return projectResponseCount(raw, createSHA, model, instruction, aicapability.OpenAITextProbeMaximumOutput)
}

func projectResponseCount(raw []byte, createSHA, model, instruction string, maximum int64) (OpenAISolCountWire, error) {
	// Pin the current formal registered Responses schema. Ignore only these
	// checked create-only fields; do not drop an unrecognized input modifier.
	var create struct {
		Model        string `json:"model"`
		Input        string `json:"input"`
		Instructions string `json:"instructions"`
		Tier         string `json:"service_tier"`
		MaxOutput    int64  `json:"max_output_tokens"`
		Store        *bool  `json:"store"`
		Background   *bool  `json:"background"`
	}
	violations, err := strict.UnmarshalStrict(raw, &create, strict.DisallowDuplicateFields, strict.DisallowUnknownFields)
	if err != nil || len(violations) != 0 || !utf8.Valid(raw) || len(raw) > 1024 ||
		create.Model != model || create.Input != openAITextProbeInput || create.Instructions != instruction ||
		create.Tier != "default" || create.MaxOutput != maximum ||
		create.Store == nil || *create.Store || create.Background == nil || *create.Background || wireSHA(raw) != createSHA {
		return OpenAISolCountWire{}, ErrOpenAISolCountWire
	}
	count := responses.InputTokenCountParams{Model: openai.String(create.Model), Instructions: openai.String(create.Instructions),
		Input: responses.InputTokenCountParamsInputUnion{OfString: openai.String(create.Input)}}
	body, err := json.Marshal(count)
	if err != nil || len(body) > 1024 {
		return OpenAISolCountWire{}, ErrOpenAISolCountWire
	}
	return OpenAISolCountWire{Endpoint: OpenAISolCountEndpoint, Body: body, CountSHA: wireSHA(body), CreateSHA: createSHA}, nil
}

func wireSHA(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

// ReadOpenAISolCount measures the returned input only. Even a well-formed
// count below 128 does not guarantee the provider's next generation/billing.
func ReadOpenAISolCount(raw []byte) (int64, error) {
	return readFixedResponseCount(raw)
}

func readFixedResponseCount(raw []byte) (int64, error) {
	return readBoundedResponseCount(raw, aicapability.OpenAITextProbeMaximumInput)
}
func readBoundedResponseCount(raw []byte, maximum int64) (int64, error) {
	if len(raw) == 0 || len(raw) > 1024 || !utf8.Valid(raw) {
		return 0, ErrOpenAISolCountWire
	}
	var response struct {
		Object string `json:"object"`
		Input  *int64 `json:"input_tokens"`
	}
	violations, err := strict.UnmarshalStrict(raw, &response, strict.DisallowDuplicateFields, strict.DisallowUnknownFields)
	if err != nil || len(violations) != 0 || response.Object != "response.input_tokens" || response.Input == nil || *response.Input <= 0 {
		return 0, ErrOpenAISolCountWire
	}
	if *response.Input > maximum {
		return 0, ErrOpenAISolCountLimit
	}
	return *response.Input, nil
}
