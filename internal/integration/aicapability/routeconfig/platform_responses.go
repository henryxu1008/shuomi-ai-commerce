package routeconfiguration

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// PlatformTextEvidence is deployment-owned admission evidence, never a form
// field. Catalog listings and platform publication are not evidence.
type PlatformTextEvidence struct {
	ConnectionID            string                   `json:"connectionId"`
	CredentialReference     string                   `json:"credentialReference"`
	Model                   string                   `json:"model"`
	Version                 string                   `json:"version"`
	Purposes                []aicapability.Operation `json:"purposes"`
	MaximumPromptTokens     int64                    `json:"maximumPromptTokens"`
	MaximumCompletionTokens int64                    `json:"maximumCompletionTokens"`
	InputMicrosPerMillion   int64                    `json:"inputMicrosPerMillion"`
	OutputMicrosPerMillion  int64                    `json:"outputMicrosPerMillion"`
}

func ValidatePlatformTextEvidence(rows []PlatformTextEvidence) error {
	if len(rows) > 128 {
		return d.ErrInvalid
	}
	seen := map[[2]string]bool{}
	for _, row := range rows {
		key := [2]string{row.ConnectionID, row.Model}
		if !credential.IsRegisteredConnection(row.ConnectionID) || !d.ValidFact(row.CredentialReference, 128) ||
			!strings.HasPrefix(row.CredentialReference, "channel-credential-v1:") || !d.ValidFact(row.Model, 128) ||
			!d.ValidFact(row.Version, 128) || row.MaximumPromptTokens < 1 || row.MaximumPromptTokens > 272000 ||
			row.MaximumCompletionTokens < 1 || row.MaximumCompletionTokens > 4096 ||
			row.InputMicrosPerMillion <= 0 || row.OutputMicrosPerMillion <= 0 ||
			len(row.Purposes) == 0 || len(row.Purposes) > 16 || seen[key] {
			return d.ErrInvalid
		}
		seen[key] = true
		for _, op := range row.Purposes {
			if !(d.Scope{OrganizationID: "scope", Capability: string(op)}).Valid() ||
				!aicapability.SupportsObservedUsageFailure(op) || aicapability.VisionTextOperation(op) {
				return d.ErrInvalid
			}
		}
	}
	return nil
}

func (s *PlatformChannels) publishTextModel(ctx context.Context, tx d.CredentialReader, input PlatformPublishInput, revision string) (d.Payload, error) {
	if input.TextModel == nil {
		return d.Payload{}, d.ErrInvalid
	}
	connection := input.Channel.ConnectionID
	reader, ok := tx.(d.CurrentReader)
	if !ok {
		return d.Payload{}, d.ErrUnavailable
	}
	release, current, err := readPlatformChannel(ctx, reader, connection)
	if errors.Is(err, d.ErrNotFound) {
		release, current = d.PlatformChannel{ConnectionID: connection, Organizations: []string{}}, d.NoRevision
	} else if err != nil {
		return d.Payload{}, err
	}
	if current != input.ExpectedRevision {
		return d.Payload{}, d.ErrConflict
	}
	if err := release.SetTextModel(*input.TextModel, revision); err != nil {
		return d.Payload{}, err
	}
	i := slices.IndexFunc(release.TextModels, func(row d.PlatformTextModel) bool { return row.Model == input.TextModel.Model })
	model := release.TextModels[i]
	for _, org := range model.Organizations {
		resolved, err := s.resolveTextModel(ctx, org, connection, model)
		if err != nil {
			return d.Payload{}, err
		}
		qualified, err := s.Catalog.qualifyDefinitions(ctx, org, d.ModelCategoryText, model.Reference(connection), resolved)
		if err != nil {
			return d.Payload{}, err
		}
		if !qualified.Ready {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
	}
	return d.Payload{PlatformChannel: &release}, nil
}

func (s *PlatformChannels) textModelEvidence(connection, credentialReference, model string) (PlatformTextEvidence, bool) {
	for _, evidence := range s.TextEvidence {
		if evidence.ConnectionID == connection && evidence.CredentialReference == credentialReference && evidence.Model == model {
			return evidence, true
		}
	}
	return PlatformTextEvidence{}, false
}

func (s *PlatformChannels) resolveTextModel(ctx context.Context, org, connection string, model d.PlatformTextModel) (modelDefinitions, error) {
	result := modelDefinitions{owner: credential.PlatformOwner, billingMode: aicapability.ModelPlatformPoints,
		publication: model.PublicationVersion, reason: "MODEL_EVIDENCE_MISSING", model: model.Model}
	managed := s.Catalog.Managed
	registration, err := managed.Registrations.Registration(ctx, credential.PlatformOwner, connection)
	if err != nil || registration.Template != credential.GRSaiResponsesTemplate || registration.ConnectionID != connection || registration.OrganizationID != credential.PlatformOwner {
		return result, d.ErrUnavailable
	}
	result.label = registration.Name
	metadata, err := managed.Metadata.Metadata(ctx, credential.PlatformOwner, connection)
	if err != nil || metadata.ConnectionID != connection || metadata.OrganizationID != credential.PlatformOwner ||
		metadata.BaseURL != credential.GRSaiResponsesBaseURL || metadata.Provider != "grsai" ||
		metadata.Channel != credential.GRSaiResponsesChannel {
		return result, d.ErrUnavailable
	}
	if !metadata.Enabled || !metadata.KeyPresent {
		result.reason = "CHANNEL_DISABLED"
		return result, nil
	}
	evidence, verified := s.textModelEvidence(connection, metadata.Reference, model.Model)
	if !verified {
		return result, nil
	}
	ref := model.Reference(connection)
	chat := false
	for _, scope := range managed.Catalog.Scopes(org) {
		op := aicapability.Operation(scope.Capability)
		if scope.Capability == d.ImageCapability || aicapability.VisionTextOperation(op) {
			continue
		}
		if !slices.Contains(evidence.Purposes, op) {
			result.reason = "OPEN_CONSUMER_MISSING"
			return result, nil
		}
		chat = chat || op == aicapability.OperationAIWorkbenchChatPlan
		var anchor Definition
		for _, id := range managed.Catalog.Candidates(scope) {
			def := managed.Catalog.definitions[scope][id]
			if def.Text != nil {
				anchor = def
				break
			}
		}
		if anchor.Text == nil {
			result.reason = "OPEN_CONSUMER_MISSING"
			return result, nil
		}
		profile := anchor.Text.ShapeProfile()
		profile.ClientName, profile.ConnectionID, profile.ModelID = ref.ID, connection, model.Model
		profile.AdapterKind, profile.AdapterPolicyVersion, profile.ProviderID = string(governed.AdapterGRSaiResponses), governed.GRSaiResponsesPolicy, "grsai"
		profile.EndpointIdentityDigest = governed.EndpointIdentityDigest(credential.GRSaiResponsesBaseURL)
		profile.ThinkingMode, profile.UsageMappingVersion = "", aicapability.ReferenceTextTotalsV1
		profile.OfficialTariff = aicapability.OfficialModelTariff{}
		profile.Currency, profile.CostPricingVersion = "CNY", evidence.Version
		profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = evidence.InputMicrosPerMillion, evidence.OutputMicrosPerMillion
		profile.MaximumPromptTokens = min(profile.MaximumPromptTokens, evidence.MaximumPromptTokens)
		profile.MaximumCompletionTokens = min(profile.MaximumCompletionTokens, evidence.MaximumCompletionTokens)
		profile.ImagePromptTokenEstimate = 0
		if !governed.ValidRouteShape(profile, op) {
			result.reason = "OPEN_CONSUMER_MISSING"
			return result, nil
		}
		result.values = append(result.values, Definition{Scope: scope, Text: &governed.RoutePolicy{Profile: profile,
			AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest, AdmittedCredentialVersion: evidence.CredentialReference}, ConnectionID: connection,
			CredentialOwner: credential.PlatformOwner, ConnectionProvider: "grsai", Manufacturer: "openai",
			ConnectionEndpoint: credential.GRSaiResponsesBaseURL, Region: "global", ServiceType: "standard-sync",
			Channel: credential.GRSaiResponsesChannel, PriceID: model.PriceID, ReferenceVersion: ref.Version,
			BoundEvidenceVersion: evidence.Version, MaximumCostMicros: anchor.MaximumCostMicros, MaximumMicropoints: anchor.MaximumMicropoints})
	}
	if chat {
		result.reason = ""
	}
	return result, nil
}
