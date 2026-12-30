package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"slices"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
)

// PlatformTextEvidence is deployment-owned admission evidence, never a form
// field. Catalog listings and platform publication are not evidence.
type PlatformTextEvidence struct {
	ConnectionID                     string                   `json:"connectionId"`
	CredentialReference              string                   `json:"credentialReference"`
	Model                            string                   `json:"model"`
	ProductPlanningContract          string                   `json:"productPlanningContract,omitempty"`
	ProjectSellingPointsContract     string                   `json:"projectSellingPointsContract,omitempty"`
	ProjectSellingPointsPlanSHA256   string                   `json:"projectSellingPointsPlanSha256,omitempty"`
	Version                          string                   `json:"version"`
	Purposes                         []aicapability.Operation `json:"purposes"`
	MaximumPromptTokens              int64                    `json:"maximumPromptTokens"`
	MaximumCompletionTokens          int64                    `json:"maximumCompletionTokens"`
	InputMicrosPerMillion            int64                    `json:"inputMicrosPerMillion"`
	OutputMicrosPerMillion           int64                    `json:"outputMicrosPerMillion"`
	adapterPolicy                    string
	textCapacity                     aicapability.TextCapacityEvidence
	purposeLimits                    []BailianTextPurposeLimit
	verifiedShortTaskPriceVersion    string
	projectSellingPointsProofVersion string
}

// OpenAITextEvidence records qualification for the official standard Responses
// route. Prices and FX come only from the published platform price catalog.
type OpenAITextEvidence = StandardResponsesTextEvidence

type StandardResponsesTextEvidence struct {
	ConnectionID                   string                            `json:"connectionId"`
	CredentialReference            string                            `json:"credentialReference"`
	Model                          string                            `json:"model"`
	ProductPlanningContract        string                            `json:"productPlanningContract,omitempty"`
	ProjectSellingPointsContract   string                            `json:"projectSellingPointsContract,omitempty"`
	ProjectSellingPointsPlanSHA256 string                            `json:"projectSellingPointsPlanSha256,omitempty"`
	ServiceTier                    string                            `json:"serviceTier"`
	OpenAIWirePolicy               string                            `json:"openaiWirePolicy,omitempty"`
	Version                        string                            `json:"version"`
	Purposes                       []aicapability.Operation          `json:"purposes"`
	MaximumPromptTokens            int64                             `json:"maximumPromptTokens"`
	MaximumCompletionTokens        int64                             `json:"maximumCompletionTokens"`
	TextCapacity                   aicapability.TextCapacityEvidence `json:"textCapacity,omitzero"`
}

type BailianTextEvidence struct {
	StandardResponsesTextEvidence
	EndpointDigest                   string                                     `json:"endpointDigest"`
	PurposeLimits                    []BailianTextPurposeLimit                  `json:"purposeLimits,omitempty"`
	ShortTaskVerificationRevision    string                                     `json:"shortTaskVerificationRevision,omitempty"`
	ProjectSellingPointsVerification *BailianSellingPointsVerificationRefs      `json:"projectSellingPointsVerification,omitempty"`
	ConfirmedChatSellingPoints       *BailianConfirmedChatSellingPointsEvidence `json:"confirmedChatSellingPoints,omitempty"`
}

type BailianSellingPointsVerificationRefs struct {
	PlanningRevision string `json:"planningRevision"`
	ContentRevision  string `json:"contentRevision"`
}

type BailianTextPurposeLimit struct {
	Operation               aicapability.Operation `json:"operation"`
	MaximumPromptTokens     int64                  `json:"maximumPromptTokens"`
	MaximumCompletionTokens int64                  `json:"maximumCompletionTokens"`
	// SkillCapacity is separately verified for this exact intent or draft wire.
	SkillCapacity       aicapability.TextCapacityEvidence `json:"skillCapacity,omitzero"`
	ProjectPlanEstimate *BailianProjectPlanEstimate       `json:"projectPlanEstimate,omitempty"`
}

type BailianProjectPlanEstimate struct {
	SchemaSHA256 string                            `json:"schemaSha256"`
	Capacity     aicapability.TextCapacityEvidence `json:"capacity"`
}

func ValidateBailianTextEvidence(rows []BailianTextEvidence) error {
	if len(rows) > 128 {
		return d.ErrInvalid
	}
	seen := map[string]bool{}
	for _, row := range rows {
		digest, err := hex.DecodeString(row.EndpointDigest)
		if err != nil || len(digest) != 32 || strings.ToLower(row.EndpointDigest) != row.EndpointDigest ||
			row.OpenAIWirePolicy != "" || !validStandardTextEvidence(row.StandardResponsesTextEvidence, credential.BailianResponsesModel) ||
			!row.validPurposeLimits() || !row.validShortBusinessEvidence() ||
			row.ConfirmedChatSellingPoints != nil && !row.validConfirmedChatSellingPoints() || seen[row.ConnectionID] {
			return d.ErrInvalid
		}
		seen[row.ConnectionID] = true
	}
	return nil
}

func (row BailianTextEvidence) validPurposeLimits() bool {
	for i, operation := range row.Purposes {
		if slices.Contains(row.Purposes[:i], operation) {
			return false
		}
	}
	if row.PurposeLimits == nil {
		return true
	}
	seen := make(map[aicapability.Operation]bool, len(row.Purposes))
	for _, limit := range row.PurposeLimits {
		if !slices.Contains(row.Purposes, limit.Operation) || seen[limit.Operation] ||
			limit.MaximumPromptTokens < 1 || limit.MaximumPromptTokens > row.MaximumPromptTokens ||
			limit.MaximumCompletionTokens < 16 || limit.MaximumCompletionTokens > row.MaximumCompletionTokens {
			return false
		}
		if capacity := limit.SkillCapacity; capacity != (aicapability.TextCapacityEvidence{}) &&
			((limit.Operation != aicapability.OperationAIWorkbenchChatIntent && limit.Operation != aicapability.OperationAIWorkbenchSkillAuthoring) ||
				!capacity.UsesEstimate() || !capacity.Valid() || capacity.EndpointDigest != row.EndpointDigest ||
				capacity.OutputTokens < 16 || capacity.OutputTokens > 4096) {
			return false
		}
		if limit.ProjectPlanEstimate != nil && limit.Operation != aicapability.OperationAIWorkbenchProjectPlan {
			return false
		}
		seen[limit.Operation] = true
	}
	for _, op := range row.Purposes {
		// A missing project-plan limit disables that capability at resolution.
		// It does not invalidate the evidence for another text consumer.
		if op != aicapability.OperationAIWorkbenchProjectPlan && !seen[op] {
			return false
		}
	}
	return true
}

func (row BailianTextEvidence) validShortBusinessEvidence() bool {
	if row.ShortTaskVerificationRevision == "" {
		return true
	}
	if !d.ValidFact(row.ShortTaskVerificationRevision, 128) {
		return false
	}
	planning, authoring := false, false
	for _, limit := range row.PurposeLimits {
		planning = planning || limit.Operation == aicapability.OperationAIWorkbenchChatPlan
		authoring = authoring || limit.Operation == aicapability.OperationAIWorkbenchSkillAuthoring
	}
	return planning && authoring
}

func ValidateOpenAITextEvidence(rows []OpenAITextEvidence) error {
	if len(rows) > 128 {
		return d.ErrInvalid
	}
	seen := map[[2]string]bool{}
	for _, row := range rows {
		key := [2]string{row.ConnectionID, row.Model}
		model := credential.OpenAIResponsesModel
		switch row.OpenAIWirePolicy {
		case "", governed.OpenAIResponsesPolicy:
		case governed.OpenAIRegisteredResponsesPolicy:
			if !aicapability.ValidRegisteredPlatformTextModel(row.Model) || row.ProductPlanningContract != "" || row.ProjectSellingPointsContract != "" || row.ProjectSellingPointsPlanSHA256 != "" {
				return d.ErrInvalid
			}
			model = row.Model
		default:
			return d.ErrInvalid
		}
		if !validStandardTextEvidence(row, model) || seen[key] {
			return d.ErrInvalid
		}
		seen[key] = true
	}
	return nil
}

func validStandardTextEvidence(row StandardResponsesTextEvidence, model string) bool {
	return credential.IsRegisteredConnection(row.ConnectionID) && d.ValidFact(row.CredentialReference, 128) &&
		strings.HasPrefix(row.CredentialReference, "channel-credential-v1:") && row.Model == model && row.ServiceTier == "default" &&
		d.ValidFact(row.Version, 128) && row.MaximumPromptTokens >= 1 && row.MaximumPromptTokens <= 272000 &&
		row.MaximumCompletionTokens >= 16 && row.MaximumCompletionTokens <= 4096 && validResponsesPurposes(row.Purposes) &&
		validProductPlanningEvidence(row.ProductPlanningContract, row.Purposes) && validProjectSellingPointsEvidence(row.ProjectSellingPointsContract, row.Purposes) &&
		(row.TextCapacity == (aicapability.TextCapacityEvidence{}) || row.TextCapacity.Valid())
}

func (row StandardResponsesTextEvidence) qualification() PlatformTextEvidence {
	return PlatformTextEvidence{
		ConnectionID: row.ConnectionID, CredentialReference: row.CredentialReference, Model: row.Model,
		Version: row.Version, Purposes: row.Purposes, MaximumPromptTokens: row.MaximumPromptTokens,
		MaximumCompletionTokens: row.MaximumCompletionTokens, ProductPlanningContract: row.ProductPlanningContract,
		ProjectSellingPointsContract:   row.ProjectSellingPointsContract,
		ProjectSellingPointsPlanSHA256: row.ProjectSellingPointsPlanSHA256,
		textCapacity:                   row.TextCapacity,
	}
}

func validProductPlanningEvidence(contract string, purposes []aicapability.Operation) bool {
	return contract == "" || contract == aicapability.ProductPlanningSchemaVersion &&
		slices.Contains(purposes, aicapability.OperationAIWorkbenchChatPlan) &&
		slices.Contains(purposes, aicapability.OperationProductContentDecision)
}

func validResponsesPurposes(purposes []aicapability.Operation) bool {
	if len(purposes) == 0 || len(purposes) > 16 {
		return false
	}
	for _, op := range purposes {
		if !(d.Scope{OrganizationID: "scope", Capability: string(op)}).Valid() ||
			!aicapability.SupportsObservedUsageFailure(op) || aicapability.VisionTextOperation(op) {
			return false
		}
	}
	return true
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
			!validResponsesPurposes(row.Purposes) || !validProductPlanningEvidence(row.ProductPlanningContract, row.Purposes) ||
			!validProjectSellingPointsEvidence(row.ProjectSellingPointsContract, row.Purposes) || seen[key] {
			return d.ErrInvalid
		}
		seen[key] = true
	}
	return nil
}

func validProjectSellingPointsEvidence(contract string, purposes []aicapability.Operation) bool {
	return contract == "" || contract == aicapability.ProjectSellingPointsContractVersion &&
		slices.Contains(purposes, aicapability.OperationAIWorkbenchChatPlan) &&
		slices.Contains(purposes, aicapability.OperationProductContentDecision)
}

func (s *PlatformChannels) publishTextModel(ctx context.Context, tx d.CredentialReader, input PlatformPublishInput, revision, template string) (d.Payload, error) {
	if input.TextModel == nil {
		return d.Payload{}, d.ErrInvalid
	}
	// The original single-model templates retain their existing contract. Only
	// the additive scope on the existing OfficialMini account accepts other IDs.
	if input.RegisteredText {
		if template != credential.OpenAIResponsesTemplate && template != providerpreset.PresetTextPolicy || !aicapability.ValidRegisteredPlatformTextModel(input.TextModel.Model) ||
			template == credential.OpenAIResponsesTemplate && input.TextModel.Model == aicapability.SingleImageMiniModel {
			return d.Payload{}, d.ErrInvalid
		}
	} else if template == credential.OpenAIResponsesTemplate && input.TextModel.Model != credential.OpenAIResponsesModel ||
		template == credential.BailianResponsesTemplate && input.TextModel.Model != credential.BailianResponsesModel {
		return d.Payload{}, d.ErrInvalid
	}
	connection := input.Channel.ConnectionID
	reader, ok := tx.(d.CurrentReader)
	if !ok {
		return d.Payload{}, d.ErrUnavailable
	}
	release, current, err := readPlatformChannelInScope(ctx, reader, connection, input.RegisteredText)
	if errors.Is(err, d.ErrNotFound) {
		release, current = d.PlatformChannel{ConnectionID: connection, Organizations: []string{}}, d.NoRevision
	} else if err != nil {
		return d.Payload{}, err
	}
	if current != input.ExpectedRevision {
		return d.Payload{}, d.ErrConflict
	}
	i := slices.IndexFunc(release.TextModels, func(row d.PlatformTextModel) bool { return row.Model == input.TextModel.Model })
	if input.ModelAction == "register" && i >= 0 || input.ModelAction != "register" && i < 0 {
		return d.Payload{}, d.ErrConflict
	}
	// Fixed templates above have exactly one server-declared candidate. Other
	// new IDs must come from the directory for this account and key version.
	if i < 0 && (input.RegisteredText || template == credential.GRSaiResponsesTemplate) &&
		(s.DirectorySelection == nil || !s.DirectorySelection(template, connection, input.ExpectedConnectionRevision, input.TextModel.Model)) &&
		!(template == credential.OpenAIResponsesTemplate && input.RegisteredText && s.savedOfficialDraftMatches(ctx, reader, connection, input.TextModel.Model)) {
		return d.Payload{}, d.ErrNeedsConfiguration
	}
	var before d.PlatformTextModel
	if i >= 0 {
		before = release.TextModels[i]
	}
	if input.ModelAction == "configure" {
		meta, err := s.Catalog.Managed.Metadata.Metadata(ctx, credential.PlatformOwner, connection)
		if err != nil {
			return d.Payload{}, d.ErrUnavailable
		}
		evidence, ok := s.textModelEvidence(ctx, template, connection, meta.Reference, input.TextModel.Model, meta.BaseURL, release.TextModels[i].PriceID)
		if !ok || !evidence.supportsProfile(input.CapabilityProfile) || template == credential.BailianResponsesTemplate && input.CapabilityProfile == "project-selling-points" && evidence.verifiedShortTaskPriceVersion == "" {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
		switch input.CapabilityProfile {
		case "product-planning":
			if release.TextModels[i].ProductPlanningContract != "" {
				return d.Payload{}, d.ErrConflict
			}
			release.TextModels[i].ProductPlanningContract = evidence.ProductPlanningContract
		case "project-selling-points":
			if release.TextModels[i].ProjectSellingPointsContract != "" {
				return d.Payload{}, d.ErrConflict
			}
			release.TextModels[i].ProjectSellingPointsContract = evidence.ProjectSellingPointsContract
		}
		release.TextModels[i].Version, release.TextModels[i].PublicationVersion = revision, revision
	} else {
		if err := release.SetTextModel(*input.TextModel, revision); err != nil {
			return d.Payload{}, err
		}
		if i < 0 {
			i = len(release.TextModels) - 1
		}
	}
	model := release.TextModels[i]
	if input.RegisteredText && before.PriceID != "" && before.PriceID != model.PriceID {
		book, e := reader.Current(ctx, d.PlatformPricesScope())
		if e != nil && !errors.Is(e, d.ErrNotFound) {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
		if a := findAuto(book.Payload.PlatformPrices, connection, model.Model); a != nil && a.OpenAIProtocol != "" && a.PriceID == before.PriceID {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
	}
	if input.RegisteredText && model.PriceID != "" && before.PriceID != model.PriceID {
		published, err := reader.Current(ctx, d.PlatformPricesScope())
		if err != nil || published.Payload.PlatformPrices == nil {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
		now := time.Now().UTC()
		if !slices.ContainsFunc(published.Payload.PlatformPrices.Prices, func(p d.PublishedModelPrice) bool {
			return p.ID == model.PriceID && p.PlatformConnectionID == connection && p.Model == model.Model &&
				p.Provider == "openai" && p.Channel == credential.OfficialOpenAIChannel && p.Region == "global" &&
				p.Currency == "USD" && p.ServiceType == "standard-sync" && p.UsageVersion == aicapability.ReferenceTextTotalsV1 &&
				!now.Before(p.EffectiveFrom) && now.Before(p.EffectiveUntil)
		}) {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
	}
	for _, org := range model.Organizations {
		// Revocation must remain possible even if a proof has expired. Only new grants
		// or execution changes require the affected organization's current evidence.
		if before.Version == model.Version && len(model.Organizations) < len(before.Organizations) && slices.Contains(before.Organizations, org) {
			continue
		}
		resolved, err := s.resolveTextModelForScope(ctx, org, connection, model, d.Scope{})
		if err != nil {
			return d.Payload{}, err
		}
		if model.ProjectSellingPointsContract != "" && !resolved.projectSellingPointsReady {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
		qualified, err := s.Catalog.qualifyDefinitions(ctx, org, d.ModelCategoryText, model.Reference(connection), resolved)
		if err != nil {
			return d.Payload{}, err
		}
		if model.ProjectSellingPointsContract != "" || model.ProductPlanningContract != "" {
			for _, op := range []aicapability.Operation{aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationProductContentDecision} {
				if op == aicapability.OperationProductContentDecision && model.ProjectSellingPointsContract == "" {
					continue
				}
				if _, ok := qualified.TextProfiles[string(op)]; !ok {
					return d.Payload{}, d.ErrNeedsConfiguration
				}
				if capacity := qualified.TextCapacities[string(op)]; capacity != (aicapability.TextCapacityEvidence{}) && (!capacity.CurrentAt(time.Now()) || !capacity.MatchesProfile(qualified.TextProfiles[string(op)])) {
					return d.Payload{}, d.ErrNeedsConfiguration
				}
			}
		}
		if !qualified.Ready {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
	}
	payload := d.Payload{PlatformChannel: &release}
	if input.RegisteredText {
		payload.PlatformRegisteredTextCredentialRevision = input.ExpectedConnectionRevision
	}
	return payload, nil
}

func isPlatformResponsesTemplate(template string) bool {
	return template == credential.GRSaiResponsesTemplate || template == credential.OpenAIResponsesTemplate || template == credential.BailianResponsesTemplate
}

// Official evidence carries no cost rates. In that path the published tariff
// supplies them after the candidate's credential and price have been resolved.
func (s *PlatformChannels) textModelEvidence(ctx context.Context, template, connection, credentialReference, model, baseURL, priceID string) (PlatformTextEvidence, bool) {
	if template == credential.BailianResponsesTemplate {
		if !governed.ValidAdapterEndpoint(governed.AdapterBailianResponses, baseURL) {
			return PlatformTextEvidence{}, false
		}
		digest := governed.EndpointIdentityDigest(baseURL)
		for _, row := range s.BailianTextEvidence {
			if row.ConnectionID == connection && row.CredentialReference == credentialReference && row.Model == model &&
				row.EndpointDigest == digest && ValidateBailianTextEvidence([]BailianTextEvidence{row}) == nil {
				evidence := row.qualification()
				evidence.purposeLimits = row.PurposeLimits
				if row.ShortTaskVerificationRevision != "" {
					target, version, err := s.verifiedBailianTarget(ctx, connection, credentialReference, digest, true)
					if err != nil || version != row.ShortTaskVerificationRevision || target.priceID != priceID {
						return PlatformTextEvidence{}, false
					}
					evidence.verifiedShortTaskPriceVersion = target.tariff.PriceVersion
					versionDigest := sha256.Sum256([]byte(evidence.Version + "\x00" + version))
					evidence.Version = hex.EncodeToString(versionDigest[:])
				}
				if evidence.ProjectSellingPointsContract != "" {
					evidence.projectSellingPointsProofVersion = s.currentBailianSellingPointsProof(ctx, connection, priceID, row)
					if evidence.projectSellingPointsProofVersion == "" {
						evidence.ProjectSellingPointsContract = ""
					}
				}
				return evidence, true
			}
		}
		return PlatformTextEvidence{}, false
	}
	if template == credential.OpenAIResponsesTemplate {
		if baseURL != credential.OfficialOpenAIBaseURL {
			return PlatformTextEvidence{}, false
		}
		for _, row := range s.OpenAITextEvidence {
			if row.ConnectionID == connection && row.CredentialReference == credentialReference && row.Model == model &&
				ValidateOpenAITextEvidence([]OpenAITextEvidence{row}) == nil {
				// A separate response proof cannot replace a tested enterprise
				// protocol, including after that feature has been disabled.
				if priceID != "" && s.Reader != nil {
					book, err := s.Reader.Current(ctx, d.PlatformPricesScope())
					if err != nil && !errors.Is(err, d.ErrNotFound) {
						return PlatformTextEvidence{}, false
					}
					if a := findAuto(book.Payload.PlatformPrices, connection, model); a != nil && a.OpenAIProtocol != "" && a.PriceID == priceID {
						return PlatformTextEvidence{}, false
					}
				}
				evidence := row.qualification()
				evidence.adapterPolicy = row.OpenAIWirePolicy
				if evidence.adapterPolicy == "" {
					evidence.adapterPolicy = governed.OpenAIResponsesPolicy
				}
				if evidence.ProjectSellingPointsPlanSHA256 != sellerVerificationSchemaDigest(aicapability.OperationAIWorkbenchChatPlan) {
					evidence.ProjectSellingPointsContract = ""
				}
				return evidence, true
			}
		}
		return PlatformTextEvidence{}, false
	}
	if template != credential.GRSaiResponsesTemplate {
		return PlatformTextEvidence{}, false
	}
	for _, evidence := range s.TextEvidence {
		if evidence.ConnectionID == connection && evidence.CredentialReference == credentialReference && evidence.Model == model &&
			ValidatePlatformTextEvidence([]PlatformTextEvidence{evidence}) == nil {
			if evidence.ProjectSellingPointsPlanSHA256 != sellerVerificationSchemaDigest(aicapability.OperationAIWorkbenchChatPlan) {
				evidence.ProjectSellingPointsContract = ""
			}
			return evidence, true
		}
	}
	return PlatformTextEvidence{}, false
}

func (s *PlatformChannels) resolveTextModel(ctx context.Context, org, connection string, model d.PlatformTextModel) (modelDefinitions, error) {
	return s.resolveTextModelForScope(ctx, org, connection, model, d.Scope{})
}

func (s *PlatformChannels) resolveTextModelForScope(ctx context.Context, org, connection string, model d.PlatformTextModel, optionalScope d.Scope) (modelDefinitions, error) {
	result := modelDefinitions{owner: credential.PlatformOwner, billingMode: aicapability.ModelPlatformPoints,
		publication: model.PublicationVersion, reason: "MODEL_EVIDENCE_MISSING", model: model.Model, optionalScope: optionalScope}
	managed := s.Catalog.Managed
	registration, err := managed.Registrations.Registration(ctx, credential.PlatformOwner, connection)
	if _, preset := providerpreset.PlatformTextProfile(registration.Template); err == nil && preset {
		result.label = registration.Name
		if registration.OrganizationID != credential.PlatformOwner || registration.ConnectionID != connection || optionalScope != (d.Scope{}) || org == "" || org != s.PresetEnterpriseOrganization() || model.PriceID == "" || model.ProductPlanningContract != "" || model.ProjectSellingPointsContract != "" {
			return result, nil
		}
		t, e := s.textTestTarget(ctx, connection, model.Model)
		if e != nil || !t.preset || t.meta.Channel != registration.Template || t.version != model.Version || s.TextTests.eligible(t, s.Catalog.now()) != "" {
			return result, nil
		}
		return s.enterpriseTextDefinitions(org, model, t, result)
	}
	if err == nil && registration.Template == providerpreset.PlatformBailianTextSetup {
		return s.bailianDefinitions(ctx, org, connection, model, registration, result)
	}
	if err != nil || (!isPlatformResponsesTemplate(registration.Template) && registration.Template != credential.OfficialMiniTemplate) || registration.ConnectionID != connection || registration.OrganizationID != credential.PlatformOwner {
		return result, d.ErrUnavailable
	}
	result.label = registration.Name
	endpoint, provider, channel := credential.GRSaiResponsesBaseURL, "grsai", credential.GRSaiResponsesChannel
	adapter, policy := governed.AdapterGRSaiResponses, governed.GRSaiResponsesPolicy
	manufacturer, region := "openai", "global"
	metadata, err := managed.Metadata.Metadata(ctx, credential.PlatformOwner, connection)
	if err != nil || metadata.ConnectionID != connection || metadata.OrganizationID != credential.PlatformOwner {
		return result, d.ErrUnavailable
	}
	effectiveTemplate := registration.Template
	if effectiveTemplate == credential.OfficialMiniTemplate {
		effectiveTemplate = credential.OpenAIResponsesTemplate
	}
	switch effectiveTemplate {
	case credential.OpenAIResponsesTemplate:
		endpoint, provider, channel = credential.OfficialOpenAIBaseURL, "openai", credential.OfficialOpenAIChannel
		adapter, policy = governed.AdapterOpenAIResponses, governed.OpenAIResponsesPolicy
	case credential.BailianResponsesTemplate:
		endpoint = credential.BailianResponsesBaseURL(metadata.BaseURL)
		provider, channel = credential.BailianResponsesProvider, credential.BailianResponsesChannel
		manufacturer, region = "qwen", credential.BailianResponsesRegion
		adapter, policy = governed.AdapterBailianResponses, governed.BailianResponsesPolicy
	}
	if endpoint == "" || metadata.BaseURL != endpoint || metadata.Provider != provider || metadata.Channel != channel ||
		(adapter == governed.AdapterBailianResponses || registration.Template == credential.OfficialMiniTemplate) && metadata.Region != region {
		return result, d.ErrUnavailable
	}
	if !metadata.Enabled || !metadata.KeyPresent {
		result.reason = "CHANNEL_DISABLED"
		return result, nil
	}
	evidence, verified := s.textModelEvidence(ctx, effectiveTemplate, connection, metadata.Reference, model.Model, metadata.BaseURL, model.PriceID)
	if !verified {
		if registration.Template == credential.OfficialMiniTemplate && optionalScope == (d.Scope{}) && s.openAIEnterpriseAccount(connection, metadata.Revision) &&
			org == s.FixedMiniPurposes.OrganizationID && model.PriceID != "" && model.ProductPlanningContract == "" && model.ProjectSellingPointsContract == "" {
			t, e := s.textTestTarget(ctx, connection, model.Model)
			if e == nil && t.enterpriseOpenAI && t.meta == metadata && t.version == model.Version && s.TextTests.eligible(t, s.Catalog.now()) == "" {
				return s.enterpriseTextDefinitions(org, model, t, result)
			}
		}
		return result, nil
	}
	if adapter == governed.AdapterOpenAIResponses {
		policy = evidence.adapterPolicy
	}
	if optionalScope == (d.Scope{}) {
		result.productPlanningContract = model.ProductPlanningContract
		if result.productPlanningContract != "" && result.productPlanningContract != evidence.ProductPlanningContract {
			return result, nil
		}
	}
	result.verifiedShortTaskPriceVersion = evidence.verifiedShortTaskPriceVersion
	ref := model.Reference(connection)
	scopes := managed.Catalog.sharedScopes(org)
	if optionalScope == (d.Scope{}) {
		result.projectSellingPointsContract = model.ProjectSellingPointsContract
		hasPlanning := slices.Contains(scopes, d.Scope{OrganizationID: org, Capability: string(aicapability.OperationAIWorkbenchChatPlan)})
		hasExecution := slices.Contains(scopes, d.Scope{OrganizationID: org, Capability: string(aicapability.OperationProductContentDecision)})
		sellingPointsEvidence := hasPlanning && hasExecution && evidence.ProjectSellingPointsContract == aicapability.ProjectSellingPointsContractVersion &&
			(adapter != governed.AdapterBailianResponses || result.verifiedShortTaskPriceVersion != "")
		result.projectSellingPointsReady = sellingPointsEvidence && result.projectSellingPointsContract == evidence.ProjectSellingPointsContract
	}
	required := aicapability.OperationAIWorkbenchChatPlan
	if optionalScope != (d.Scope{}) {
		scopes = []d.Scope{optionalScope}
		required = aicapability.OperationAIWorkbenchProjectPlan
		if adapter != governed.AdapterBailianResponses || result.verifiedShortTaskPriceVersion == "" {
			return result, nil
		}
	}
	foundRequired := false
	for _, scope := range scopes {
		op := aicapability.Operation(scope.Capability)
		if scope.Capability == d.ImageCapability || aicapability.VisionTextOperation(op) {
			continue
		}
		if !slices.Contains(evidence.Purposes, op) {
			result.reason = "OPEN_CONSUMER_MISSING"
			return result, nil
		}
		foundRequired = foundRequired || op == required
		var anchor Definition
		for _, id := range managed.Catalog.Candidates(scope) {
			def := managed.Catalog.definitions[scope][id]
			if def.Text == nil || optionalScope != (d.Scope{}) &&
				(def.MaximumMicropoints < 0 || !d.ValidFact(def.ReferenceVersion, 128) ||
					!d.ValidFact(def.ConnectionID, 128) || !d.ValidFact(def.PriceID, 128)) {
				continue
			}
			anchor = def
			break
		}
		if anchor.Text == nil {
			result.reason = "OPEN_CONSUMER_MISSING"
			return result, nil
		}
		profile := anchor.Text.ShapeProfile()
		profile.ClientName, profile.ConnectionID, profile.ModelID = ref.ID, connection, model.Model
		profile.AdapterKind, profile.AdapterPolicyVersion, profile.ProviderID = string(adapter), policy, provider
		if result.verifiedShortTaskPriceVersion != "" && governed.BailianShortBusinessPurpose(op) {
			profile.AdapterPolicyVersion = governed.BailianShortBusinessPolicy
		}
		profile.EndpointIdentityDigest = governed.EndpointIdentityDigest(endpoint)
		profile.ThinkingMode, profile.UsageMappingVersion = "", aicapability.ReferenceTextTotalsV1
		profile.OfficialTariff = aicapability.OfficialModelTariff{}
		profile.Currency, profile.CostPricingVersion = "CNY", evidence.Version
		profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = evidence.InputMicrosPerMillion, evidence.OutputMicrosPerMillion
		profile.MaximumPromptTokens = min(profile.MaximumPromptTokens, evidence.MaximumPromptTokens)
		profile.MaximumCompletionTokens = min(profile.MaximumCompletionTokens, evidence.MaximumCompletionTokens)
		i := slices.IndexFunc(evidence.purposeLimits, func(limit BailianTextPurposeLimit) bool { return limit.Operation == op })
		if op == aicapability.OperationAIWorkbenchProjectPlan && i < 0 &&
			(optionalScope != (d.Scope{}) || evidence.purposeLimits != nil) {
			return result, nil
		}
		if i >= 0 {
			limit := evidence.purposeLimits[i]
			profile.MaximumPromptTokens = min(profile.MaximumPromptTokens, limit.MaximumPromptTokens)
			profile.MaximumCompletionTokens = min(profile.MaximumCompletionTokens, limit.MaximumCompletionTokens)
			if op == aicapability.OperationAIWorkbenchChatPlan && profile.PromptVersion == einoplanner.ProductContextPromptVersion {
				profile.PromptVersion = einoplanner.BailianProductContextPromptVersion
			}
			if op == aicapability.OperationProductContentDecision && profile.PromptVersion == agentconfig.ContentPromptVersion && profile.OutputSchemaVersion == agentconfig.ContentActionVersion {
				profile.PromptVersion = agentconfig.BailianContentPromptVersion
			}
		}
		if optionalScope != (d.Scope{}) {
			profile.AdapterPolicyVersion = aicapability.BailianOptionalProjectPlanPolicy
			profile.MaximumPromptTokens = min(profile.MaximumPromptTokens, governed.BailianProjectPlanInputCap)
			profile.MaximumCompletionTokens = min(profile.MaximumCompletionTokens, governed.BailianProjectPlanOutputCap)
			if anchor.MaximumMicropoints == 0 || anchor.MaximumMicropoints > bailianProjectPlanMaximumMicropoints {
				anchor.MaximumMicropoints = bailianProjectPlanMaximumMicropoints
			}
		}
		profile.ImagePromptTokenEstimate = 0
		if adapter == governed.AdapterGRSaiResponses && !governed.ValidRouteShape(profile, op) {
			result.reason = "OPEN_CONSUMER_MISSING"
			return result, nil
		}
		productPlanning := op == aicapability.OperationAIWorkbenchChatPlan && result.productPlanningContract == aicapability.ProductPlanningSchemaVersion
		if productPlanning && !governed.SupportsProductPlanning(profile) {
			return result, nil
		}
		var capacity aicapability.TextCapacityEvidence
		var strictBounds aicapability.PlanningTokenBounds
		if adapter == governed.AdapterBailianResponses && i >= 0 && optionalScope == (d.Scope{}) {
			capacity = evidence.purposeLimits[i].SkillCapacity
		}
		if optionalScope == (d.Scope{}) && (op == aicapability.OperationAIWorkbenchChatPlan || op == aicapability.OperationProductContentDecision) {
			capacity = evidence.textCapacity
		}
		if optionalScope != (d.Scope{}) && managed.Catalog.estimatedProjectPlans[scope] {
			qualified := evidence.purposeLimits[i].ProjectPlanEstimate
			if qualified == nil {
				return result, nil
			}
			format := aicapability.BailianProjectPlanFormat(aicapability.BailianEstimatedProjectPlanPolicy)
			digest := sha256.Sum256([]byte(format))
			capacity = qualified.Capacity
			if qualified.SchemaSHA256 != hex.EncodeToString(digest[:]) || profile.PromptVersion != pc.PlanPromptVersion ||
				profile.OutputSchemaVersion != pc.PlanSchemaVersion || !capacity.Valid() || !capacity.UsesEstimate() ||
				capacity.EndpointDigest != profile.EndpointIdentityDigest || capacity.InputTokens > profile.MaximumPromptTokens ||
				capacity.OutputTokens < 16 || capacity.OutputTokens > profile.MaximumCompletionTokens ||
				capacity.PriceVersion != result.verifiedShortTaskPriceVersion {
				return result, nil
			}
			profile.AdapterPolicyVersion = aicapability.BailianEstimatedProjectPlanPolicy
		}
		if productPlanning && profile.AdapterPolicyVersion == governed.BailianShortBusinessPolicy && i >= 0 &&
			capacity.Valid() && !capacity.UsesEstimate() {
			limit := evidence.purposeLimits[i]
			strictBounds = aicapability.PlanningTokenBounds{InputTokens: min(limit.MaximumPromptTokens, capacity.InputTokens),
				OutputTokens: min(limit.MaximumCompletionTokens, capacity.OutputTokens)}
		}
		result.values = append(result.values, Definition{Scope: scope, Text: &governed.RoutePolicy{Profile: profile, TextCapacity: capacity,
			StrictProductPlanningBounds:    strictBounds,
			AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest, AdmittedCredentialVersion: evidence.CredentialReference}, ConnectionID: connection,
			CredentialOwner: credential.PlatformOwner, ConnectionProvider: provider, Manufacturer: manufacturer,
			ConnectionEndpoint: endpoint, Region: region, ServiceType: "standard-sync",
			Channel: channel, PriceID: model.PriceID, ReferenceVersion: ref.Version,
			ProductPlanningReady: productPlanning, ProjectSellingPointsPublished: result.projectSellingPointsContract != "",
			ProjectSellingPointsReady:        result.projectSellingPointsReady,
			ProjectSellingPointsProofVersion: evidence.projectSellingPointsProofVersion,
			BoundEvidenceVersion:             evidence.Version, MaximumCostMicros: anchor.MaximumCostMicros, MaximumMicropoints: anchor.MaximumMicropoints})
	}
	if foundRequired {
		result.reason = ""
	}
	return result, nil
}

func (e PlatformTextEvidence) supportsProfile(profile string) bool {
	if !slices.Contains(e.Purposes, aicapability.OperationAIWorkbenchChatPlan) || e.textCapacity != (aicapability.TextCapacityEvidence{}) && !e.textCapacity.CurrentAt(time.Now()) {
		return false
	}
	switch profile {
	case "product-planning":
		return e.ProductPlanningContract == aicapability.ProductPlanningSchemaVersion
	case "project-selling-points":
		return e.ProjectSellingPointsContract == aicapability.ProjectSellingPointsContractVersion && slices.Contains(e.Purposes, aicapability.OperationProductContentDecision)
	}
	return false
}
