package routeconfiguration

import (
	"context"
	"errors"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// PlatformChatTargetInspection reports stored facts, not a provider test,
// cost quote or dispatch approval.
type PlatformChatTargetInspection struct {
	Registration       string `json:"registration"`
	StoredKey          bool   `json:"storedKey"`
	CredentialRevision int64  `json:"credentialRevision,omitempty"`
	ModelVersion       string `json:"modelVersion,omitempty"`
	Region             string `json:"region,omitempty"`
	ReferencePrice     string `json:"referencePrice"`
	Currency           string `json:"currency"`
}

func (s *PlatformChannels) InspectPlatformChatTarget(ctx context.Context, provider, connection, model string) PlatformChatTargetInspection {
	out := PlatformChatTargetInspection{Registration: "unavailable", ReferencePrice: "unchecked"}
	if s == nil || s.Catalog == nil || !credential.IsRegisteredConnection(connection) || !aicapability.ValidRegisteredPlainChatModel(model) {
		return out
	}
	var meta credential.Metadata
	var entry d.PlatformTextModel
	var err error
	switch provider {
	case "openai":
		out.Currency = "USD"
		t, e := s.openAITextTarget(ctx, connection, model)
		meta, entry, err = t.meta, t.model, e
	case "bailian":
		out.Currency = "CNY"
		meta, err = s.bailianPlatformMetadata(ctx, connection)
		if err != nil {
			break
		}
		if _, ok := governed.NewBailianPlainChatVerificationWire(meta.BaseURL, model, 32); !ok {
			err = d.ErrUnavailable
			break
		}
		release, _, e := s.read(ctx, connection)
		err = e
		if err != nil {
			break
		}
		i := slices.IndexFunc(release.TextModels, func(m d.PlatformTextModel) bool { return m.Model == model })
		if i < 0 {
			err = d.ErrNotFound
		} else {
			entry = release.TextModels[i]
		}
	default:
		return out
	}
	if err != nil {
		if errors.Is(err, d.ErrNotFound) || errors.Is(err, credential.ErrNotFound) {
			out.Registration = "not_registered"
		}
		return out
	}
	out.StoredKey, out.CredentialRevision, out.ModelVersion, out.Region = meta.KeyPresent, meta.Revision, entry.Version, meta.Region
	out.Registration = "registered"
	if !meta.Enabled || !meta.KeyPresent {
		out.Registration = "inactive"
	}
	snapshot, err := s.Catalog.Prices.Current(ctx)
	if err != nil || snapshot.Payload.PlatformPrices == nil {
		if errors.Is(err, d.ErrNotFound) {
			out.ReferencePrice = "missing"
		}
		return out
	}
	out.ReferencePrice = "missing"
	now := s.Catalog.now()
	for _, price := range snapshot.Payload.PlatformPrices.Prices {
		if price.PlatformConnectionID != connection || price.Model != model || price.Region != meta.Region ||
			price.Currency != out.Currency || now.Before(price.EffectiveFrom) || !now.Before(price.EffectiveUntil) {
			continue
		}
		if provider == "openai" && price.ID == entry.PriceID && price.Provider == "openai" && price.Channel == credential.OfficialOpenAIChannel &&
			price.ServiceType == "standard-sync" && (price.UsageVersion == "openai-text-v1" || price.UsageVersion == aicapability.ReferenceTextTotalsV1) ||
			provider == "bailian" && price.Provider == "qwen" && price.Channel == aicapability.BailianPlainChatVerificationPriceChannel &&
				price.ServiceType == "ordinary-chat-verification" && price.UsageVersion == aicapability.ReferenceTextTotalsV1 {
			if out.ReferencePrice == "published" {
				out.ReferencePrice = "ambiguous"
				break
			}
			out.ReferencePrice = "published"
		}
	}
	return out
}
