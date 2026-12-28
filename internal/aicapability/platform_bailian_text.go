package aicapability

import (
	"encoding/base64"
	"encoding/hex"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

const PlatformBailianTextPolicy = "platform-bailian-chat-completions-v1"
const PlatformTextJSONInstruction = "\n仅输出一个符合上述要求的 JSON 对象。"
const PlatformChannelOwner = "platform-model-channel-owner"

// PlatformTextBindingID is shared by publication and the per-request profile
// check. A valid ID alone establishes neither a grant nor a selection.
func PlatformTextBindingID(connection, model string) string {
	if !IsScopedCommandID("uc-", connection) {
		return ""
	}
	encode := func(id string) string {
		raw, _ := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	id := ScopedCommandID("", "platform-text-model-v1", connection, PlatformChannelOwner, model)
	return "pmt-" + encode(strings.TrimPrefix(connection, "uc-")) + "." + encode(id)
}

func (p ModelProfile) PlatformBailianShape() bool {
	return p.AdapterPolicyVersion == PlatformBailianTextPolicy && p.ProviderID == "bailian" &&
		p.AdapterKind == "openai-compatible" && p.UsageMappingVersion == ReferenceTextTotalsV1 &&
		p.BillingMode == ModelPlatformPoints && p.Currency == "USD" && p.ImagePromptTokenEstimate == 0 &&
		ValidRegisteredPlatformTextModel(p.ModelID) && p.ClientName != "" && p.ClientName == PlatformTextBindingID(p.ConnectionID, p.ModelID) &&
		validTextDigest(p.EndpointIdentityDigest) && p.MaximumCompletionTokens > BailianPlainChatVerificationOutputTolerance
}

func (p ModelProfile) PlatformBailianText() bool {
	t := p.OfficialTariff
	return p.PlatformBailianShape() && t.Channel == providerpreset.PlatformBailianTextSetup &&
		t.Model == p.ModelID && t.WireModel == "" && t.UsageVersion == ReferenceTextTotalsV1 && t.Currency == "CNY" && p.Validate() == nil
}

func (p ModelProfile) SupportsBoundedTextAllocation() bool {
	return p.SupportsMiniTextAllocation() || p.UnifiedEnterpriseText()
}

// PlatformTextConnection decodes the account in a platform text binding. An ID is not a grant.
func PlatformTextConnection(id string) string {
	first, second, ok := strings.Cut(strings.TrimPrefix(id, "pmt-"), ".")
	if !ok {
		return ""
	}
	decode := func(value string) (string, bool) {
		if len(value) != 22 {
			return "", false
		}
		data, err := base64.RawURLEncoding.Strict().DecodeString(value)
		if err != nil || len(data) != 16 {
			return "", false
		}
		raw := hex.EncodeToString(data)
		id := raw[:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:]
		if !IsScopedCommandID("", id) {
			return "", false
		}
		return id, true
	}
	connection, ok := decode(first)
	if !ok {
		return ""
	}
	if _, ok := decode(second); !ok {
		return ""
	}
	return "uc-" + connection
}
