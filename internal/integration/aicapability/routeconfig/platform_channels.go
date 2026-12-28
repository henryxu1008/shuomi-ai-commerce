package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

type PlatformChannels struct {
	// Confirms a completed text answer against its original message run.
	ConfirmChatReply func(context.Context, aicapability.InvocationRecord) (bool, error)
	OpenAIImageStop  func(context.Context, string, string) (bool, error)
	// Bound to the authenticated requester for each write, never a client field.
	DirectorySelection                func(template, connection string, credentialRevision int64, model string) bool
	DirectoryHint                     func(connection string, credentialRevision int64, model string) DirectoryHint
	TextTests                         *TextTests
	FixedMiniPurposes                 *FixedMiniPurposes
	MaintainerOrganization, ProjectID string
	ProductImageMaximumMicropoints    int64
	AbilityMaximumMicropoints         int64
	GRSaiProductImageRiskPolicy       func(context.Context) (aicapability.TextEstimatePolicy, error)
	Reader                            d.CurrentReader
	Writer                            d.Repository
	Catalog                           *SharedCatalog
	Management                        *credential.Management
	StoreRouteChoiceApprovalTarget    *d.BailianStoreRouteChoiceApproval
	VerificationSecrets               credential.SecretReader
	OpenAITextProbe                   *PlatformOpenAITextProbe
	// Deliberately absent from normal startup: no trusted production bounds or tariff evidence.
	OpenAIFixedMiniDiagnostic *FixedMiniDiagnostic
	// Installed only by the isolated ordinary-Chat fixture, never runtime startup.
	OpenAIPlainChatVerification        *PlatformOpenAITextProbe
	BailianPlainChatVerification       *PlatformBailianPlainChatVerification
	SharedBailianVerification          *SharedBailianVerification
	TextEvidence                       []PlatformTextEvidence
	OpenAITextEvidence                 []OpenAITextEvidence
	BailianTextEvidence                []BailianTextEvidence
	ConfirmedChatVerification          *BailianConfirmedChatVerification
	DescriptionPilot                   *BailianDescriptionPilot
	ContentVerification                *BailianContentVerification
	IndependentContentConfirmation     *BailianIndependentContentConfirmation
	IndependentContentQuote            *BailianIndependentContentQuote
	ProjectPlanPilot                   *BailianProjectPlanPilot
	ProjectPlanPilotMaximumCostMicros  int64
	BailianResponsesRegistration       bool
	OpenAIResponsesRegistration        bool
	OfficialOpenAIModelDraftConnection string
	GRSaiResponsesRegistration         bool
	PlatformGRSaiImageRegistration     bool
	OwnedGRSaiImageRegistration        bool
	IsolatedPlatformTextTitle          *IsolatedPlatformTextTitle
	// Empty in normal startup. Once published, the stable connection remains
	// protected in RouteConfig even if this activation setting is absent.
	PlatformGRSaiAutoFillConnection string

	// The approval target is injected by the trusted composition. Current startup leaves it unset.
	BailianAcquisitionTitleApprovalTarget *d.BailianAcquisitionTitleApproval
}

// VerifiedPlatformPurpose exposes the qualified operations only. Payer,
// credentials, price and enterprise availability are not implied.
type VerifiedPlatformPurpose struct {
	PlainChatReady bool                     `json:"plainChatReady,omitempty"`
	Model          string                   `json:"model"`
	Purposes       []aicapability.Operation `json:"purposes"`
}

type PlatformChannelView struct {
	PendingAbilityPrices           []PendingAbilityPrice        `json:"pendingAbilityPrices,omitempty"`
	PendingTextPrices              []PendingTextPrice           `json:"pendingTextPrices,omitempty"`
	ModelAbilities                 []ModelAbilities             `json:"modelAbilities,omitempty"`
	TextProvider                   *PlatformTextProvider        `json:"textProvider,omitempty"`
	BailianEnterpriseText          bool                         `json:"bailianEnterpriseText,omitempty"`
	VerifiedPurposes               []VerifiedPlatformPurpose    `json:"verifiedPurposes,omitempty"`
	Services                       PlatformAccountServices      `json:"services"`
	Connection                     credential.ManagedConnection `json:"connection"`
	Publication                    *d.PlatformChannel           `json:"publication,omitempty"`
	Revision                       string                       `json:"revision"`
	SellingPointsAvailable         []string                     `json:"sellingPointsAvailable,omitempty"`
	SellingPointsConfigured        []string                     `json:"sellingPointsConfigured,omitempty"`
	PlanningAvailable              []string                     `json:"planningAvailable,omitempty"`
	PlanningConfigured             []string                     `json:"planningConfigured,omitempty"`
	VerifiedTextModels             []string                     `json:"verifiedTextModels,omitempty"`
	VerifiedOpenAITextProbes       []string                     `json:"verifiedOpenAITextProbes,omitempty"`
	PlainChatVerificationAvailable bool                         `json:"plainChatVerificationAvailable,omitempty"`
	ModelDraft                     *PlatformModelDraftView      `json:"modelDraft,omitempty"`
	BailianChatDrafts              *PlatformBailianDraftView    `json:"bailianChatDrafts,omitempty"`
	RegisteredText                 *PlatformRegisteredTextView  `json:"registeredText,omitempty"`
}

type PlatformPublishInput struct {
	ExpectedRevision           string                    `json:"expectedRevision"`
	Channel                    d.PlatformChannel         `json:"channel"`
	ModelAction                string                    `json:"modelAction,omitempty"`
	ExpectedConnectionRevision int64                     `json:"expectedConnectionRevision,string,omitempty"`
	CapabilityProfile          string                    `json:"capabilityProfile,omitempty"`
	TextModel                  *d.PlatformTextModelInput `json:"textModel,omitempty"`
	RegisteredText             bool                      `json:"registeredText,omitempty"`
}

func (s *PlatformChannels) read(ctx context.Context, connection string) (d.PlatformChannel, string, error) {
	return readPlatformChannel(ctx, s.Reader, connection)
}

func readPlatformChannel(ctx context.Context, reader d.CurrentReader, connection string) (d.PlatformChannel, string, error) {
	return readPlatformChannelInScope(ctx, reader, connection, false)
}

func readPlatformChannelInScope(ctx context.Context, reader d.CurrentReader, connection string, registered bool) (d.PlatformChannel, string, error) {
	scope := d.PlatformChannelScope(connection)
	if registered {
		scope = d.PlatformRegisteredTextScope(connection)
	}
	r, err := reader.Current(ctx, scope)
	if err != nil {
		return d.PlatformChannel{}, "", err
	}
	p := r.Payload.PlatformChannel
	if r.Scope != scope || r.SchemaVersion != 1 || p == nil || p.Validate(connection) != nil || registered && (len(p.TextModels) == 0 || r.Payload.PlatformRegisteredTextCredentialRevision <= 0) {
		return d.PlatformChannel{}, "", d.ErrUnavailable
	}
	return *p, r.ID, nil
}

func (s *PlatformChannels) CatalogOrganizations() []string {
	return s.catalogOrganizations(false)
}

func (s *PlatformChannels) CatalogResponsesOrganizations() []string {
	return s.catalogOrganizations(true)
}

func (s *PlatformChannels) catalogOrganizations(responses bool) []string {
	orgs := []string{}
	seen := map[string]bool{}
	for scope := range s.Catalog.Catalog.definitions {
		org := scope.OrganizationID
		if seen[org] {
			continue
		}
		if responses && scope.Capability == string(aicapability.OperationAIWorkbenchChatPlan) ||
			!responses && s.Catalog.Managed.Supports(org, credential.OfficialMiniTemplate) {
			seen[org] = true
			orgs = append(orgs, org)
		}
	}
	sort.Strings(orgs)
	return orgs
}

func (s *PlatformChannels) List(ctx context.Context) ([]PlatformChannelView, error) {
	rows, err := s.Management.RegisteredConnections(ctx, credential.PlatformOwner)
	if err != nil {
		return nil, err
	}
	out := make([]PlatformChannelView, 0, len(rows))
	for _, row := range rows {
		v := PlatformChannelView{TextProvider: s.textProvider(row), Connection: row, Revision: d.NoRevision, Services: platformAccountServices(row)}
		if row.Registration != nil {
			if s.presetEnabled(row.Registration.Template) {
				v.Services.Text = "organizations"
			} else if providerpreset.IsCredentialSetup(row.Registration.Template) {
				v.BailianChatDrafts = s.bailianDraftView(ctx, row)
				if row.Registration.Template == providerpreset.PlatformBailianTextSetup {
					if err := s.listBailianEnterprise(ctx, &v); err != nil {
						return nil, err
					}
				}
				out = append(out, v)
				continue
			}
		}
		publication, rev, err := s.read(ctx, row.ConnectionID)
		v.RegisteredText = s.registeredTextView(ctx, row)
		if err != nil && !errors.Is(err, d.ErrNotFound) {
			return nil, err
		}
		if err == nil {
			v.Publication, v.Revision = &publication, rev
		}
		models := publication.TextModels
		template := ""
		if row.Registration != nil {
			template = row.Registration.Template
		}
		if v.RegisteredText != nil && !v.RegisteredText.Unavailable {
			models = v.RegisteredText.Models
			template = credential.OpenAIResponsesTemplate
		}
		if probe := s.openAIProbe(true); probe != nil {
			v.PlainChatVerificationAvailable = slices.ContainsFunc(probe.Grant.Targets, func(target PlatformOpenAITextProbeTarget) bool {
				return target.ConnectionID == row.ConnectionID
			})
		}
		if s.BailianPlainChatVerification != nil && template == credential.BailianResponsesTemplate {
			v.PlainChatVerificationAvailable = slices.ContainsFunc(s.BailianPlainChatVerification.Approvals, func(approval BailianPlainChatApproval) bool {
				return approval.ConnectionID == row.ConnectionID
			})
		}
		if len(models) > 0 {
			for _, model := range models {
				if model.ProjectSellingPointsContract != "" {
					v.SellingPointsConfigured = append(v.SellingPointsConfigured, model.Model)
				}
				if model.ProductPlanningContract != "" {
					v.PlanningConfigured = append(v.PlanningConfigured, model.Model)
				}
			}
			if row.Registration != nil && row.Enabled && row.KeyPresent {
				meta, err := s.Catalog.Managed.Metadata.Metadata(ctx, credential.PlatformOwner, row.ConnectionID)
				if err != nil {
					return nil, err
				}
				for _, model := range models {
					if s.OpenAITextProbe != nil && template == credential.OpenAIResponsesTemplate && s.verifiedOpenAITextProbe(ctx, s.MaintainerOrganization, row.ConnectionID, model.Model) {
						v.VerifiedOpenAITextProbes = append(v.VerifiedOpenAITextProbes, model.Model)
					}
					if v.RegisteredText != nil && v.RegisteredText.EnterpriseOrganizations != nil && len(*v.RegisteredText.EnterpriseOrganizations) == 1 {
						if proof, ready := s.enterpriseTextPurposes(ctx, (*v.RegisteredText.EnterpriseOrganizations)[0], row.ConnectionID, model); ready {
							v.VerifiedTextModels = append(v.VerifiedTextModels, model.Model)
							v.VerifiedPurposes = append(v.VerifiedPurposes, proof)
							continue
						}
					}
					evidence, ok := s.textModelEvidence(ctx, template, row.ConnectionID, meta.Reference, model.Model, meta.BaseURL, model.PriceID)
					if ok && (model.ProductPlanningContract == "" || model.ProductPlanningContract == evidence.ProductPlanningContract) {
						planning := evidence.supportsProfile("product-planning")
						selling := evidence.supportsProfile("project-selling-points") && (row.Registration.Template != credential.BailianResponsesTemplate || evidence.verifiedShortTaskPriceVersion != "")
						if (model.ProductPlanningContract == "" || planning) && (model.ProjectSellingPointsContract == "" || selling) {
							v.VerifiedTextModels = append(v.VerifiedTextModels, model.Model)
							if len(evidence.Purposes) > 0 {
								v.VerifiedPurposes = append(v.VerifiedPurposes, VerifiedPlatformPurpose{Model: model.Model, Purposes: slices.Clone(evidence.Purposes)})
							}
						}
						if selling {
							v.SellingPointsAvailable = append(v.SellingPointsAvailable, model.Model)
						}
						if planning {
							v.PlanningAvailable = append(v.PlanningAvailable, model.Model)
						}
					}
				}
			}
		}
		v.ModelDraft, err = s.modelDraftView(ctx, row)
		if err != nil {
			// Inability to read an optional held-back draft must not take the
			// published model, the channel or another provider out of settings.
			v.ModelDraft = &PlatformModelDraftView{Unavailable: true}
		}
		out = append(out, v)
	}
	for i := range out {
		out[i].ModelAbilities = s.platformModelAbilities(ctx, out[i])
	}
	return out, nil
}

func (s *PlatformChannels) Publish(ctx context.Context, actor, key string, input PlatformPublishInput) (d.Revision, error) {
	if input.RegisteredText || input.ModelAction != "" || input.CapabilityProfile != "" || input.ExpectedConnectionRevision != 0 {
		return d.Revision{}, d.ErrInvalid
	}
	return s.publish(ctx, actor, key, input, nil)
}

// PublishModel adds a draft or applies a verified capability without editing prices or organization grants.
func (s *PlatformChannels) PublishModel(ctx context.Context, actor, key string, input PlatformPublishInput, authorize func(context.Context) bool) (d.Revision, error) {
	if authorize == nil || !authorize(ctx) {
		return d.Revision{}, ErrModelQueryForbidden
	}
	if input.CapabilityProfile == BailianPlainChatDraftProfile {
		return s.registerBailianChatDraft(ctx, actor, key, input, authorize)
	}
	if input.CapabilityProfile == OfficialOpenAIModelDraftProfile {
		if input.RegisteredText {
			return d.Revision{}, d.ErrInvalid
		}
		return s.registerOfficialOpenAIModelDraft(ctx, actor, key, input, authorize)
	}
	if input.ExpectedConnectionRevision <= 0 || input.TextModel == nil || input.TextModel.PriceID != "" || len(input.TextModel.Organizations) > 0 ||
		input.RegisteredText && input.ModelAction != "register" ||
		input.ModelAction != "register" && input.ModelAction != "configure" || input.ModelAction == "configure" && input.CapabilityProfile != "product-planning" && input.CapabilityProfile != "project-selling-points" {
		return d.Revision{}, d.ErrInvalid
	}
	return s.publish(ctx, actor, key, input, authorize)
}

func (s *PlatformChannels) publish(ctx context.Context, actor, key string, input PlatformPublishInput, authorize func(context.Context) bool) (d.Revision, error) {
	release := input.Channel
	if release.Validate(release.ConnectionID) != nil || len(release.TextModels) != 0 ||
		input.TextModel != nil && (input.TextModel.Validate() != nil || release.PriceID != "" || len(release.Organizations) != 0) || !d.ValidFact(actor, 128) || !d.ValidFact(key, 128) || !d.ValidFact(input.ExpectedRevision, 128) {
		return d.Revision{}, d.ErrInvalid
	}
	ident, err := json.Marshal(struct {
		Actor string
		Input PlatformPublishInput
	}{actor, input})
	if err != nil {
		return d.Revision{}, d.ErrInvalid
	}
	digest := sha256.Sum256(ident)
	scope := d.PlatformChannelScope(release.ConnectionID)
	if input.RegisteredText {
		scope = d.PlatformRegisteredTextScope(release.ConnectionID)
	}
	var check func(context.Context) error
	if authorize != nil {
		check = func(ctx context.Context) error {
			if !authorize(ctx) {
				return ErrModelQueryForbidden
			}
			return nil
		}
	}
	return s.Writer.Publish(ctx, d.Command{Scope: scope, ActorID: actor, Key: key, AuthorizeWrite: check, Fingerprint: hex.EncodeToString(digest[:]), Input: d.Input{ExpectedRevision: input.ExpectedRevision}},
		func(tx d.CredentialReader, revision string) (d.Payload, error) {
			locker, ok := tx.(interface {
				LockPlatformSelection(context.Context, string) error
			})
			if !ok {
				return d.Payload{}, d.ErrUnavailable
			}
			if err := locker.LockPlatformSelection(ctx, release.ConnectionID); err != nil {
				return d.Payload{}, err
			}
			registration, err := s.Catalog.Managed.Registrations.Registration(ctx, credential.PlatformOwner, release.ConnectionID)
			if err != nil {
				return d.Payload{}, d.ErrNotFound
			}
			if authorize != nil && input.ModelAction == "" && !input.RegisteredText {
				if registration.Template != providerpreset.PlatformBailianTextSetup {
					return d.Payload{}, d.ErrInvalid
				}
				return s.publishBailianGrant(ctx, tx, input, revision)
			}
			if authorize != nil && s.presetEnabled(registration.Template) {
				return s.presetRegistration(ctx, tx, input, revision)
			}
			if providerpreset.IsCredentialSetup(registration.Template) {
				return d.Payload{}, d.ErrNeedsConfiguration
			}
			template := registration.Template
			if input.RegisteredText {
				if authorize == nil || registration.Template != credential.OfficialMiniTemplate || input.TextModel == nil {
					return d.Payload{}, d.ErrInvalid
				}
				template = credential.OpenAIResponsesTemplate
			}
			if authorize != nil && !authorize(ctx) {
				return d.Payload{}, ErrModelQueryForbidden
			}
			if input.ModelAction != "" || input.RegisteredText {
				if !isPlatformResponsesTemplate(template) || input.ModelAction == "register" && input.CapabilityProfile != template {
					return d.Payload{}, d.ErrInvalid
				}
				meta, err := s.Catalog.Managed.Metadata.Metadata(ctx, credential.PlatformOwner, release.ConnectionID)
				if err != nil {
					return d.Payload{}, d.ErrUnavailable
				}
				if meta.OrganizationID != credential.PlatformOwner || meta.ConnectionID != release.ConnectionID || !registration.Matches(meta) ||
					input.ModelAction != "" && (!meta.Enabled || !meta.KeyPresent || meta.Revision != input.ExpectedConnectionRevision) ||
					input.RegisteredText && (meta.Revision != input.ExpectedConnectionRevision || meta.Provider != "openai" ||
						meta.Channel != credential.OfficialOpenAIChannel || meta.BaseURL != credential.OfficialOpenAIBaseURL || meta.Region != "global") {
					return d.Payload{}, d.ErrConflict
				}
			}
			if template == credential.PlatformGRSaiImageTemplate {
				return d.Payload{}, d.ErrInvalid
			}
			if isPlatformResponsesTemplate(template) {
				return s.publishTextModel(ctx, tx, input, revision, template)
			}
			if input.TextModel != nil {
				return d.Payload{}, d.ErrInvalid
			}
			for _, org := range release.Organizations {
				resolved, err := s.resolve(ctx, org, release, "")
				if err != nil {
					return d.Payload{}, err
				}
				q, err := s.Catalog.qualifyDefinitions(ctx, org, d.ModelCategoryText, release.Reference(), resolved)
				if err != nil {
					return d.Payload{}, err
				}
				if !q.Ready {
					return d.Payload{}, d.ErrNeedsConfiguration
				}
			}
			return d.Payload{PlatformChannel: &release}, nil
		})
}

func (s *PlatformChannels) Receipt(ctx context.Context, connection, actor, key string) (d.Revision, error) {
	if !credential.IsRegisteredConnection(connection) || !d.ValidFact(key, 128) {
		return d.Revision{}, d.ErrInvalid
	}
	r, err := s.Writer.Receipt(ctx, d.PlatformChannelScope(connection), key)
	if err == nil && (r.ActorID != actor || r.Payload.PlatformChannel == nil || r.Payload.PlatformChannel.Validate(connection) != nil) {
		return d.Revision{}, d.ErrNotFound
	}
	return r, err
}

func (s *PlatformChannels) references(ctx context.Context, org string) ([]d.ModelBindingReference, error) {
	rows, err := s.Catalog.Managed.Registrations.Registrations(ctx, credential.PlatformOwner)
	if err != nil {
		return nil, d.ErrUnavailable
	}
	refs := []d.ModelBindingReference{}
	for _, row := range rows {
		if providerpreset.IsCredentialSetup(row.Template) && !s.presetEnabled(row.Template) && row.Template != providerpreset.PlatformBailianTextSetup {
			continue
		}
		p, _, err := s.read(ctx, row.ConnectionID)
		if err != nil && !errors.Is(err, d.ErrNotFound) {
			return nil, err
		}
		if err == nil && !isPlatformResponsesTemplate(row.Template) && p.Allows(org, p.Reference()) {
			refs = append(refs, p.Reference())
		}
		models := p.TextModels
		if row.Template == credential.OfficialMiniTemplate || s.presetEnabled(row.Template) {
			text, _, e := readPlatformChannelInScope(ctx, s.Reader, row.ConnectionID, true)
			// A bad additive model record must not hide the deployed Mini or other
			// accounts. The explicit pmt reference still fails closed in admitted.
			if e == nil {
				models = text.TextModels
			}
		}
		for _, model := range models {
			if slices.Contains(model.Organizations, org) {
				refs = append(refs, model.Reference(row.ConnectionID))
			}
		}
	}
	return refs, nil
}

func (s *PlatformChannels) admitted(ctx context.Context, org string, ref d.ModelBindingReference, optionalScope d.Scope) (modelDefinitions, error) {
	hidden := modelDefinitions{owner: credential.PlatformOwner, reason: "PLATFORM_ACCESS_WITHDRAWN"}
	connection := d.PlatformConnection(ref.ID)
	if connection == "" {
		return hidden, nil
	}
	registered := false
	if strings.HasPrefix(ref.ID, "pmt-") {
		reg, e := s.Catalog.Managed.Registrations.Registration(ctx, credential.PlatformOwner, connection)
		if errors.Is(e, credential.ErrNotFound) {
			return hidden, nil
		}
		if e != nil {
			return modelDefinitions{}, d.ErrUnavailable
		}
		registered = reg.Template == credential.OfficialMiniTemplate || s.presetEnabled(reg.Template)
	}
	p, rev, err := readPlatformChannelInScope(ctx, s.Reader, connection, registered)
	if errors.Is(err, d.ErrNotFound) {
		return hidden, nil
	}
	if err != nil {
		return modelDefinitions{}, err
	}
	if strings.HasPrefix(ref.ID, "pmt-") {
		for _, model := range p.TextModels {
			current := model.Reference(p.ConnectionID)
			if current.ID != ref.ID || !slices.Contains(model.Organizations, org) {
				continue
			}
			if current.Version != ref.Version {
				hidden.reason = "PLATFORM_BINDING_REPLACED"
				return hidden, nil
			}
			return s.resolveTextModelForScope(ctx, org, p.ConnectionID, model, optionalScope)
		}
		return hidden, nil
	}
	if optionalScope != (d.Scope{}) || !slices.Contains(p.Organizations, org) {
		return hidden, nil
	}
	if ref != p.Reference() {
		hidden.reason = "PLATFORM_BINDING_REPLACED"
		return hidden, nil
	}
	return s.resolve(ctx, org, p, rev)
}

func (s *PlatformChannels) resolve(ctx context.Context, org string, p d.PlatformChannel, version string) (modelDefinitions, error) {
	managed := s.Catalog.Managed
	reg, err := managed.Registrations.Registration(ctx, credential.PlatformOwner, p.ConnectionID)
	if err != nil || reg.OrganizationID != credential.PlatformOwner || reg.ConnectionID != p.ConnectionID {
		return modelDefinitions{}, d.ErrUnavailable
	}
	if providerpreset.IsCredentialSetup(reg.Template) {
		return modelDefinitions{owner: credential.PlatformOwner, reason: "BINDING_NOT_ADMITTED"}, nil
	}
	m, err := managed.Metadata.Metadata(ctx, credential.PlatformOwner, p.ConnectionID)
	if err != nil || m.OrganizationID != credential.PlatformOwner || m.ConnectionID != p.ConnectionID {
		return modelDefinitions{}, d.ErrUnavailable
	}
	result := modelDefinitions{billingMode: aicapability.ModelPlatformPoints, owner: credential.PlatformOwner, label: reg.Name, publication: version}
	// The old published fixed binding genuinely refers to Mini, even while
	// disabled or missing a consumer. Its identity is not a catalog suggestion.
	if reg.Template == credential.OfficialMiniTemplate || reg.Template == credential.CompatibleMiniTemplate {
		result.model = OpenAIQueryModel
	}
	if !m.Enabled || !m.KeyPresent {
		result.reason = "CHANNEL_DISABLED"
		return result, nil
	}
	result.values, err = managed.templates(org, reg.Template, m.BaseURL, p.ConnectionID, p.Reference().ID)
	if errors.Is(err, d.ErrNeedsConfiguration) {
		result.reason = "OPEN_CONSUMER_MISSING"
		return result, nil
	}
	if err != nil {
		return modelDefinitions{}, err
	}
	for i := range result.values {
		result.values[i].ReferenceVersion = p.Reference().Version
		result.values[i].PriceID = p.PriceID
		result.values[i].CredentialOwner = credential.PlatformOwner
	}
	if target := s.FixedMiniPurposes; target != nil && target.OrganizationID == org && target.ConnectionID == p.ConnectionID {
		if !target.restrict(&result, reg, m, p) {
			result.reason = "OPEN_CONSUMER_MISSING"
		}
	}
	return result, nil
}
