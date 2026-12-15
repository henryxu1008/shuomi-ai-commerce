package einomodel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"reflect"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	strict "sigs.k8s.io/json"
)

// SingleImageRequest binds the final serialized request to the original quote.
// It is transient transport state, never a new persisted fact or permission.
type SingleImageRequest struct {
	Image          aicapability.SingleImageInput
	System, Prompt string
}

// ValidateSingleImageContent reuses the final transport's bounded image
// decoder for the authorized preparation/consumer; it grants no send permit.
func ValidateSingleImageContent(i aicapability.SingleImageInput, content []byte) error {
	if !validSingleImageContent(i, content) {
		return ErrInvalid
	}
	return nil
}

func validSingleImageContent(i aicapability.SingleImageInput, content []byte) bool {
	if !i.Valid() || len(content) != i.ByteLength {
		return false
	}
	h := sha256.Sum256(content)
	if hex.EncodeToString(h[:]) != i.ContentSHA256 {
		return false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil || cfg.Width != i.Width || cfg.Height != i.Height ||
		format != "jpeg" && format != "png" || "image/"+format != i.MediaType {
		return false
	}
	if format == "png" && !singleFramePNG(content) {
		return false
	}
	_, decodedFormat, err := image.Decode(bytes.NewReader(content))
	return err == nil && decodedFormat == format
}

// The standard decoder verifies PNG/CRC/pixels. This bounded chunk walk only
// excludes APNG animation, which the static decoder otherwise reads as frame 1.
func singleFramePNG(raw []byte) bool {
	if len(raw) < 8 || !bytes.Equal(raw[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return false
	}
	for pos := 8; pos+12 <= len(raw); {
		n := uint64(binary.BigEndian.Uint32(raw[pos : pos+4]))
		if n > uint64(len(raw)-pos-12) {
			return false
		}
		kind := string(raw[pos+4 : pos+8])
		if kind == "acTL" || kind == "fcTL" || kind == "fdAT" {
			return false
		}
		pos += int(n) + 12
		if kind == "IEND" {
			return n == 0 && pos == len(raw)
		}
	}
	return false
}

// boundVisionText is the exact text-only intake input sent through an admitted
// vision model, with no image part, tools, or caller-defined provider options.
type boundVisionText struct{ System, Prompt string }

type chatImageRequest struct {
	proposalSchema string
	Operation      aicapability.Operation
	Images         []aicapability.SingleImageInput
	System, Prompt string
}

func validOpenAIImageWire(raw []byte, cfg GuardConfig) bool {
	limit := 1 << 20
	if cfg.chatImages != nil {
		limit = aicapability.MaximumChatImageWire
	} else if cfg.visionText == nil && (cfg.SingleImage == nil || !cfg.SingleImage.Image.Valid()) {
		return false
	}
	var envelope struct {
		Format          json.RawMessage `json:"response_format"`
		Model           string          `json:"model"`
		ReasoningEffort string          `json:"reasoning_effort"`
		ServiceTier     string          `json:"service_tier"`
		Max             int             `json:"max_completion_tokens"`
		N               int             `json:"n"`
		Store           *bool           `json:"store"`
		Stream          *bool           `json:"stream"`
		Messages        []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if !decodeClosedImageJSON(raw, &envelope, limit) ||
		envelope.Model != cfg.ModelID || envelope.Max != cfg.MaximumOutputTokens || envelope.N != 1 ||
		envelope.Store == nil || *envelope.Store || envelope.Stream != nil && *envelope.Stream ||
		envelope.ReasoningEffort != "none" || envelope.ServiceTier != "default" || len(envelope.Messages) != 2 ||
		envelope.Messages[0].Role != "system" || envelope.Messages[1].Role != "user" {
		return false
	}
	if cfg.chatImages != nil && cfg.chatImages.proposalSchema != "" {
		var actual, expected any
		if !cfg.UsageOnly || cfg.chatImages.Operation != aicapability.OperationOwnProductIntake || !decodeClosedImageJSON(envelope.Format, &actual, 16<<10) || json.Unmarshal([]byte(aicapability.IntakeResponseFormat(cfg.chatImages.proposalSchema)), &expected) != nil || !reflect.DeepEqual(actual, expected) {
			return false
		}
	} else if envelope.Format != nil {
		return false
	}
	var system string
	if cfg.visionText != nil {
		var prompt string
		return json.Unmarshal(envelope.Messages[0].Content, &system) == nil && system == cfg.visionText.System &&
			json.Unmarshal(envelope.Messages[1].Content, &prompt) == nil && prompt == cfg.visionText.Prompt
	}
	var parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL *struct {
			URL    string `json:"url"`
			Detail string `json:"detail"`
		} `json:"image_url"`
	}
	var expected chatImageRequest
	if cfg.chatImages != nil {
		expected = *cfg.chatImages
	} else {
		expected = chatImageRequest{Images: []aicapability.SingleImageInput{cfg.SingleImage.Image}, System: cfg.SingleImage.System, Prompt: cfg.SingleImage.Prompt}
	}
	if json.Unmarshal(envelope.Messages[0].Content, &system) != nil || system != expected.System ||
		!decodeClosedImageJSON(envelope.Messages[1].Content, &parts, limit) || len(parts) != len(expected.Images)+1 ||
		parts[0].Type != "text" || parts[0].Text != expected.Prompt || parts[0].ImageURL != nil {
		return false
	}
	for index, image := range expected.Images {
		part := parts[index+1]
		if part.Type != "image_url" || part.Text != "" || part.ImageURL == nil || part.ImageURL.Detail != "high" {
			return false
		}
		prefix := "data:" + image.MediaType + ";base64,"
		url := part.ImageURL.URL
		if len(url) != len(prefix)+base64.StdEncoding.EncodedLen(image.ByteLength) || url[:len(prefix)] != prefix {
			return false
		}
		content, err := base64.StdEncoding.Strict().DecodeString(url[len(prefix):])
		if err != nil || !validSingleImageContent(image, content) {
			return false
		}
	}
	return true
}

func decodeClosedSingleImageJSON(raw []byte, target any) bool {
	return decodeClosedImageJSON(raw, target, 1<<20)
}

func decodeClosedImageJSON(raw []byte, target any, limit int) bool {
	if len(raw) == 0 || len(raw) > limit {
		return false
	}
	violations, err := strict.UnmarshalStrict(raw, target, strict.DisallowDuplicateFields, strict.DisallowUnknownFields)
	return err == nil && len(violations) == 0
}

func generateSingleImage(ctx context.Context, component model.BaseChatModel, input aicapability.TextInputIdentity, guard *GuardedClient) (TextOutput, error) {
	if input.Image == nil || !validSingleImageContent(*input.Image, input.ImageContent) || guard.cfg.SingleImage == nil {
		return TextOutput{}, ErrNotDispatched
	}
	encoded := base64.StdEncoding.EncodeToString(input.ImageContent)
	part := &schema.MessageInputImage{MessagePartCommon: schema.MessagePartCommon{Base64Data: &encoded, MIMEType: input.Image.MediaType}}
	if guard.cfg.Adapter == AdapterOpenAICompatible {
		part.Detail = schema.ImageURLDetailHigh
	}
	user := &schema.Message{Role: schema.User, UserInputMultiContent: []schema.MessageInputPart{
		{Type: schema.ChatMessagePartTypeText, Text: input.Prompt},
		{Type: schema.ChatMessagePartTypeImageURL, Image: part},
	}}
	return generateMessages(ctx, component, []*schema.Message{schema.SystemMessage(input.System), user}, guard)
}

func generateChatImages(ctx context.Context, component model.BaseChatModel, input aicapability.TextInputIdentity, guard *GuardedClient) (TextOutput, error) {
	parts := []schema.MessageInputPart{{Type: schema.ChatMessagePartTypeText, Text: input.Prompt}}
	for index, image := range input.Images {
		encoded := base64.StdEncoding.EncodeToString(input.ImageContents[index])
		part := &schema.MessageInputImage{
			MessagePartCommon: schema.MessagePartCommon{Base64Data: &encoded, MIMEType: image.MediaType},
			Detail:            schema.ImageURLDetailHigh,
		}
		parts = append(parts, schema.MessageInputPart{Type: schema.ChatMessagePartTypeImageURL, Image: part})
	}
	if guard.cfg.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy {
		sources, _, ok := bailianPlanningFormat(guard.cfg.chatImages)
		if !ok || len(sources) != len(input.Images) {
			return TextOutput{}, ErrNotDispatched
		}
		user := &schema.Message{Role: schema.User, UserInputMultiContent: bailianPlanningImageParts(parts, sources, input.System)}
		return generateMessages(ctx, component, []*schema.Message{user}, guard)
	}
	user := &schema.Message{Role: schema.User, UserInputMultiContent: parts}
	return generateMessages(ctx, component, []*schema.Message{schema.SystemMessage(input.System), user}, guard)
}

func validSingleImageRequest(cfg GuardConfig) bool {
	validPurpose := cfg.AdapterPolicyVersion == aicapability.SingleImageMiniAdapterPolicy &&
		cfg.Adapter == AdapterOpenAICompatible && cfg.ProviderID == "openai" && cfg.ModelID == aicapability.SingleImageMiniModel &&
		(cfg.Endpoint == "https://api.openai.com/v1" || cfg.Endpoint == "https://api.openai.com/v1/")
	if cfg.AdapterPolicyVersion != aicapability.SingleImageMiniAdapterPolicy {
		validPurpose = aicapability.SingleImagePurpose(cfg.AdapterPolicyVersion) &&
			validFixedAdapterPolicy(cfg.Adapter, cfg.ProviderID, cfg.ModelID, cfg.AdapterPolicyVersion) &&
			cfg.BillingUsageVersion == aicapability.ReferenceTextTotalsV1
	}
	return validPurpose && cfg.SingleImage != nil && cfg.SingleImage.Image.Valid() &&
		cfg.SingleImage.System != "" && cfg.SingleImage.Prompt != "" && utf8.ValidString(cfg.SingleImage.System) && utf8.ValidString(cfg.SingleImage.Prompt) &&
		len(cfg.SingleImage.System)+len(cfg.SingleImage.Prompt) <= int(cfg.MaximumRequestBytes)
}

func validStrictOpenAIResponseUsage(raw []byte, expectedModel string) bool {
	var response struct {
		Model string          `json:"model"`
		Usage json.RawMessage `json:"usage"`
	}
	if !decodeOfficialUsage(raw, &response) || response.Model != expectedModel {
		return false
	}
	var usage struct {
		Prompt        *int64 `json:"prompt_tokens"`
		Completion    *int64 `json:"completion_tokens"`
		Total         *int64 `json:"total_tokens"`
		PromptDetails *struct {
			Cached *int64 `json:"cached_tokens"`
			Audio  *int64 `json:"audio_tokens"`
		} `json:"prompt_tokens_details"`
		CompletionDetails *struct {
			Reasoning *int64 `json:"reasoning_tokens"`
			Audio     *int64 `json:"audio_tokens"`
			Accepted  *int64 `json:"accepted_prediction_tokens"`
			Rejected  *int64 `json:"rejected_prediction_tokens"`
		} `json:"completion_tokens_details"`
	}
	// Keep unknown future billable dimensions out of this frozen mapping.
	// Other text consumers retain their independently approved usage contract.
	if !decodeClosedSingleImageJSON(response.Usage, &usage) {
		return false
	}
	zero := func(n *int64) bool { return n == nil || *n == 0 }
	if d := usage.PromptDetails; d != nil && !zero(d.Audio) {
		return false
	}
	if d := usage.CompletionDetails; d != nil && (!zero(d.Audio) || !zero(d.Accepted) || !zero(d.Rejected)) {
		return false
	}
	return true
}
