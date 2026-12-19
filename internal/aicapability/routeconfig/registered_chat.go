package routeconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const PlainChatCompletions = "chat-completions"
const PlainChatResponses = "responses"
const maxRegisteredChatProfiles = 32
const RegisteredPlainChatCapability = "ai.models.enterprise-ordinary-chat-v1"

// Deployment evidence is intentionally distinct from an account/key self-test.
// It approves only the text-only model contract and never makes a network request.
type RegisteredOfficialResponsesModel struct {
	Model            string `json:"model"`
	TextOnly         bool   `json:"textOnly"`
	ChatCompletions  bool   `json:"chatCompletions,omitempty"`
	Streaming        bool   `json:"streaming"`
	Reasoning        string `json:"reasoning"`
	EvidenceRevision string `json:"evidenceRevision"`
}

var officialResponsesSnapshot = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,110}-[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

func (m RegisteredOfficialResponsesModel) valid() bool {
	if !officialResponsesSnapshot.MatchString(m.Model) || !m.TextOnly || !m.Streaming ||
		!aicapability.ValidRegisteredResponsesReasoning(m.Reasoning) || !ValidFact(m.EvidenceRevision, 128) {
		return false
	}
	_, e := time.Parse("2006-01-02", m.Model[len(m.Model)-10:])
	return e == nil
}

func ValidRegisteredOfficialResponsesModels(models []RegisteredOfficialResponsesModel) bool {
	if len(models) > maxRegisteredChatProfiles {
		return false
	}
	seen := map[string]bool{}
	for _, m := range models {
		if !m.valid() || seen[m.Model] {
			return false
		}
		seen[m.Model] = true
	}
	return true
}

func (m RegisteredOfficialResponsesModel) digest() string {
	if !m.valid() {
		return ""
	}
	raw, _ := json.Marshal(m)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

func RegisteredPlainChatScope(org string) Scope {
	return Scope{OrganizationID: org, Capability: RegisteredPlainChatCapability}
}

type RegisteredChatProfile struct {
	ConnectionID string `json:"connectionId"`
	Model        string `json:"model"`
	Protocol     string `json:"protocol"`
}
type registeredChatBinding struct {
	RegisteredChatProfile
	CredentialReference string `json:"credentialReference"`
	EndpointDigest      string `json:"endpointDigest"`
	ProviderID          string `json:"providerId"`
	ResponsesEvidence   string `json:"responsesEvidence,omitempty"`
	ResponsesReasoning  string `json:"responsesReasoning,omitempty"`
}

type RegisteredPlainChat struct {
	Active     *registeredChatBinding  `json:"active,omitempty"`
	Models     []registeredChatBinding `json:"models"`
	UseDefault bool                    `json:"useDefault,omitempty"`
}

type RegisteredChatSelection struct {
	*RegisteredChatProfile
	UseDefault bool `json:"useDefault,omitempty"`
}

type RegisteredChatInput struct {
	RegisteredChatSelection
	ExpectedRevision           string `json:"expectedRevision"`
	ExpectedCredentialRevision int64  `json:"expectedCredentialRevision,string"`
}

type RegisteredChatChannel struct {
	ConnectionID          string   `json:"connectionId"`
	Label                 string   `json:"label"`
	Protocol              string   `json:"protocol"`
	CredentialRevision    int64    `json:"credentialRevision,string"`
	OfficialOpenAI        bool     `json:"officialOpenAI,omitempty"`
	OfficialDirectory     bool     `json:"officialDirectory,omitempty"`
	CompatibleOpenAI      bool     `json:"compatibleOpenAI,omitempty"`
	ResponsesModels       []string `json:"responsesModels,omitempty"`
	ChatCompletionsModels []string `json:"chatCompletionsModels,omitempty"`
}

type RegisteredChatOption struct {
	RegisteredChatProfile
	Ready            bool `json:"ready"`
	SavedLegacyReady bool `json:"savedLegacyReady,omitempty"`
}

type RegisteredChatView struct {
	Revision string                  `json:"revision"`
	Channels []RegisteredChatChannel `json:"channels"`
	Models   []RegisteredChatOption  `json:"models"`
	Current  *RegisteredChatOption   `json:"current,omitempty"`
}

// All model IDs are maintained in the existing versioned organization store.
// Only the single enabled enterprise may use this first ordinary Chat slice.
// The store neither reads secrets nor makes a provider request.
type RegisteredChatSettings struct {
	OrganizationID             string
	Configurable               bool
	AllowManualChatCompletions bool
	Reader                     CurrentReader
	Writer                     Repository
	Management                 *credential.Management
	Metadata                   credential.MetadataReader
	Registrations              credential.RegistrationReader
	OfficialResponsesModels    []RegisteredOfficialResponsesModel
}

func (s *RegisteredChatSettings) Enabled(org string) bool {
	return s != nil && s.Configurable && credential.ValidID(org) && org != credential.PlatformOwner && org == s.OrganizationID && s.Reader != nil && s.Writer != nil && s.Management != nil && s.Metadata != nil && s.Registrations != nil
}

func (p RegisteredChatProfile) valid() bool {
	return credential.IsRegisteredConnection(p.ConnectionID) && aicapability.ValidRegisteredPlainChatModel(p.Model) && (p.Protocol == PlainChatCompletions || p.Protocol == PlainChatResponses)
}

func (s *RegisteredChatSettings) registeredChatProvider(reg credential.Registration, m credential.Metadata, org string) string {
	if org == credential.PlatformOwner || reg.OrganizationID != org || m.OrganizationID != org || !reg.Matches(m) || !m.Enabled || !m.KeyPresent || m.Revision <= 0 {
		return ""
	}
	// Registration.Matches has already checked the entire registered target.
	if reg.Template == credential.OfficialMiniTemplate && m.Provider == "openai" && m.Channel == credential.OfficialOpenAIChannel &&
		m.Region == "global" && m.BaseURL == credential.OfficialOpenAIBaseURL {
		return "openai"
	}
	if s.AllowManualChatCompletions && reg.Template == credential.CompatibleMiniTemplate && m.Channel == credential.CompatibleOpenAIChannel &&
		m.BaseURL != "" && m.BaseURL != credential.OfficialOpenAIBaseURL && m.BaseURL == credential.CompatibleBaseURL(m.BaseURL) {
		return "openai-compatible"
	}
	return ""
}

func (s *RegisteredChatSettings) binding(ctx context.Context, org string, p RegisteredChatProfile) (registeredChatBinding, int64, error) {
	reg, err := s.Registrations.Registration(ctx, org, p.ConnectionID)
	if err != nil {
		if errors.Is(err, credential.ErrNotFound) {
			return registeredChatBinding{}, 0, ErrConflict
		}
		return registeredChatBinding{}, 0, ErrUnavailable
	}
	meta, err := s.Metadata.Metadata(ctx, org, p.ConnectionID)
	if err != nil {
		if errors.Is(err, credential.ErrNotFound) {
			return registeredChatBinding{}, 0, ErrConflict
		}
		return registeredChatBinding{}, 0, ErrUnavailable
	}
	b, err := s.registeredChatBindingFor(org, p, reg, meta)
	return b, meta.Revision, err
}

func (s *RegisteredChatSettings) registeredChatBindingFor(org string, p RegisteredChatProfile, reg credential.Registration, meta credential.Metadata) (registeredChatBinding, error) {
	provider := s.registeredChatProvider(reg, meta, org)
	if provider == "" || !p.valid() || p.Protocol == PlainChatResponses && (provider != "openai" || meta.BaseURL != credential.OfficialOpenAIBaseURL) {
		return registeredChatBinding{}, ErrConflict
	}
	b := registeredChatBinding{RegisteredChatProfile: p, CredentialReference: meta.Reference, EndpointDigest: meta.EndpointDigest, ProviderID: provider}
	if p.Protocol == PlainChatResponses {
		models := s.OfficialResponsesModels
		i := slices.IndexFunc(models, func(m RegisteredOfficialResponsesModel) bool { return m.Model == p.Model })
		if i < 0 || !ValidRegisteredOfficialResponsesModels(models) {
			return registeredChatBinding{}, ErrConflict
		}
		b.ResponsesEvidence, b.ResponsesReasoning = models[i].digest(), models[i].Reasoning
	}
	return b, nil
}

func readRegisteredChat(r Revision, org string) (*RegisteredPlainChat, error) {
	q := r.Payload.RegisteredPlainChat
	if q == nil || r.Scope != RegisteredPlainChatScope(org) || r.SchemaVersion != 1 || !ValidFact(r.ID, 128) || r.ID == NoRevision ||
		r.Payload != (Payload{RegisteredPlainChat: q}) || len(q.Models) == 0 || len(q.Models) > maxRegisteredChatProfiles || (q.Active == nil) != q.UseDefault || q.Active != nil && !slices.Contains(q.Models, *q.Active) {
		return nil, ErrUnavailable
	}
	seen := map[RegisteredChatProfile]bool{}
	for _, b := range q.Models {
		if !b.RegisteredChatProfile.valid() || seen[b.RegisteredChatProfile] || !registeredChatModelProfile(org, b, r.ID).RegisteredPlainChatProfile() {
			return nil, ErrUnavailable
		}
		seen[b.RegisteredChatProfile] = true
	}
	return q, nil
}

func registeredChatModelProfile(org string, b registeredChatBinding, version string) aicapability.ModelProfile {
	policy := aicapability.RegisteredPlainChatPolicy
	if b.Protocol == PlainChatResponses {
		policy = aicapability.RegisteredPlainResponsesPolicy
	}
	return aicapability.ModelProfile{
		BillingMode: aicapability.ModelUsageOnly, RegisteredResponsesEvidence: b.ResponsesEvidence, RegisteredResponsesReasoning: b.ResponsesReasoning, ClientName: aicapability.ScopedCommandID("um-", "enterprise-ordinary-chat-v1", org, b.ConnectionID, b.Model),
		ConnectionID: b.ConnectionID, ProviderID: b.ProviderID, ModelID: b.Model, AdapterKind: "openai-compatible", AdapterPolicyVersion: policy,
		EndpointIdentityDigest: b.EndpointDigest, CredentialVersion: b.CredentialReference, RoutingPolicyVersion: version,
		PromptVersion: aicapability.RegisteredPlainChatPrompt, OutputSchemaVersion: aicapability.RegisteredPlainChatOutput, UsageMappingVersion: aicapability.ReferenceTextTotalsV1,
		MaximumPromptTokens: aicapability.RegisteredPlainChatInputCap, MaximumCompletionTokens: aicapability.RegisteredPlainChatOutputCap,
		MaximumInputBytes: aicapability.RegisteredPlainChatWireCap, MaximumOutputBytes: aicapability.RegisteredPlainChatResponseCap, DeadlineBound: aicapability.RegisteredPlainChatDeadline,
	}
}

// A missing current revision is the only state eligible to retain original Chat.
// A selected but unusable channel clearly fails, never borrows another model.
func (s *RegisteredChatSettings) Resolve(ctx context.Context, org string) (aicapability.ModelProfile, error) {
	if s == nil || org == credential.PlatformOwner || org != s.OrganizationID || s.Reader == nil {
		return aicapability.ModelProfile{}, ErrNotFound
	}
	r, err := s.Reader.Current(ctx, RegisteredPlainChatScope(org))
	if err != nil {
		return aicapability.ModelProfile{}, err
	}
	saved, err := readRegisteredChat(r, org)
	if err != nil {
		return aicapability.ModelProfile{}, err
	}
	if saved.Active == nil { // deliberately restored default; saved alternatives remain separate
		return aicapability.ModelProfile{}, ErrNotFound
	}
	if !s.Enabled(org) {
		return aicapability.ModelProfile{}, ErrNeedsConfiguration
	}
	fresh, _, err := s.binding(ctx, org, saved.Active.RegisteredChatProfile)
	if err != nil || fresh != *saved.Active {
		return aicapability.ModelProfile{}, ErrNeedsConfiguration
	}
	return registeredChatModelProfile(org, fresh, r.ID), nil
}

func (s *RegisteredChatSettings) officialDirectoryEnabled() bool {
	return s.AllowManualChatCompletions && len(s.OfficialResponsesModels) == 0
}

func (s *RegisteredChatSettings) View(ctx context.Context, org string, officialTarget func(credential.ManagedConnection) bool) (RegisteredChatView, error) {
	out := RegisteredChatView{Revision: NoRevision, Channels: []RegisteredChatChannel{}, Models: []RegisteredChatOption{}}
	if !s.Enabled(org) {
		return out, ErrNotFound
	}
	conns, err := s.Management.RegisteredConnections(ctx, org)
	if err != nil {
		return out, ErrUnavailable
	}
	eligible := map[string]credential.Metadata{}
	capable := map[string]struct{}{}
	models := make([]string, 0, len(s.OfficialResponsesModels))
	var legacyModels []string
	if ValidRegisteredOfficialResponsesModels(s.OfficialResponsesModels) {
		for _, model := range s.OfficialResponsesModels {
			models = append(models, model.Model)
			if model.ChatCompletions {
				legacyModels = append(legacyModels, model.Model)
			}
		}
	}
	sort.Strings(models)
	sort.Strings(legacyModels)
	for _, c := range conns {
		if c.Registration == nil || c.Registration.Template != credential.OfficialMiniTemplate && c.Registration.Template != credential.CompatibleMiniTemplate {
			continue
		}
		meta := (credential.Metadata{OrganizationID: c.OrganizationID, ConnectionID: c.ConnectionID, Provider: c.Provider, Channel: c.Channel, Account: c.Account, Region: c.Region, BaseURL: c.BaseURL, Revision: c.Revision, Enabled: c.Enabled, KeyPresent: c.KeyPresent}).WithIdentity()
		if s.registeredChatProvider(*c.Registration, meta, org) == "" {
			continue
		}
		eligible[c.ConnectionID] = meta
		row := RegisteredChatChannel{ConnectionID: c.ConnectionID, Label: c.Registration.Name, Protocol: PlainChatCompletions, CredentialRevision: c.Revision}
		if c.Registration.Template == credential.OfficialMiniTemplate && meta.BaseURL == credential.OfficialOpenAIBaseURL {
			row.OfficialOpenAI = true
			row.OfficialDirectory = s.officialDirectoryEnabled() && officialTarget != nil && officialTarget(c)
			row.ResponsesModels = models
			row.ChatCompletionsModels = legacyModels
			capable[c.ConnectionID] = struct{}{}
		} else {
			row.CompatibleOpenAI = true
		}
		out.Channels = append(out.Channels, row)
	}
	r, err := s.Reader.Current(ctx, RegisteredPlainChatScope(org))
	if errors.Is(err, ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	saved, err := readRegisteredChat(r, org)
	if err != nil {
		return out, err
	}
	out.Revision = r.ID
	for _, m := range saved.Models {
		b := eligible[m.ConnectionID]
		ready := b.Reference == m.CredentialReference && b.EndpointDigest == m.EndpointDigest
		if m.Protocol == PlainChatResponses {
			_, allowed := capable[m.ConnectionID]
			ready = ready && allowed && s.responsesEvidenceCurrent(m)
		}
		// Keep old receipts and payloads readable but present one current
		// protocol per account/model in the ordinary selection view.
		visible := showRegisteredChatProfile(saved.Models, saved.Active, m)
		if !visible {
			continue
		}
		item := RegisteredChatOption{RegisteredChatProfile: m.RegisteredChatProfile, Ready: ready}
		if m.Protocol == PlainChatResponses {
			item.SavedLegacyReady = slices.ContainsFunc(saved.Models, func(legacy registeredChatBinding) bool {
				return legacy.Protocol == PlainChatCompletions && legacy.ConnectionID == m.ConnectionID && legacy.Model == m.Model &&
					legacy.ProviderID == "openai" && b.Reference == legacy.CredentialReference && b.EndpointDigest == legacy.EndpointDigest
			})
		}
		out.Models = append(out.Models, item)
		if saved.Active != nil && m == *saved.Active {
			out.Current = &item
		}
	}
	return out, nil
}

func (s *RegisteredChatSettings) responsesEvidenceCurrent(b registeredChatBinding) bool {
	if b.Protocol != PlainChatResponses || !ValidRegisteredOfficialResponsesModels(s.OfficialResponsesModels) {
		return false
	}
	return slices.ContainsFunc(s.OfficialResponsesModels, func(m RegisteredOfficialResponsesModel) bool {
		return m.Model == b.Model && m.digest() == b.ResponsesEvidence && m.Reasoning == b.ResponsesReasoning
	})
}

func sameRegisteredCredential(a, b registeredChatBinding) bool {
	return a.ProviderID == b.ProviderID && a.CredentialReference == b.CredentialReference && a.EndpointDigest == b.EndpointDigest
}

func showRegisteredChatProfile(models []registeredChatBinding, active *registeredChatBinding, current registeredChatBinding) bool {
	if active != nil && active.ConnectionID == current.ConnectionID && active.Model == current.Model {
		return *active == current
	}
	if current.Protocol == PlainChatResponses {
		return true
	}
	return !slices.ContainsFunc(models, func(m registeredChatBinding) bool {
		return m.ConnectionID == current.ConnectionID && m.Model == current.Model && m.Protocol == PlainChatResponses
	})
}

func (s *RegisteredChatSettings) Save(ctx context.Context, org, actor, key string, in RegisteredChatInput, authorize func(context.Context) error, checkDirectory func(context.Context, string) bool) (Revision, error) {
	if !s.Enabled(org) {
		return Revision{}, ErrNotFound
	}
	validSelection := in.UseDefault && in.RegisteredChatProfile == nil && in.ExpectedCredentialRevision == 0 ||
		!in.UseDefault && in.RegisteredChatProfile != nil && in.RegisteredChatProfile.valid() && in.ExpectedCredentialRevision > 0 && in.ExpectedCredentialRevision < 1<<62
	if !ValidFact(actor, 128) || !ValidFact(key, 128) || !ValidFact(in.ExpectedRevision, 128) || !validSelection || authorize == nil {
		return Revision{}, ErrInvalid
	}
	if err := authorize(ctx); err != nil {
		return Revision{}, err
	}
	scope := RegisteredPlainChatScope(org)
	raw, _ := json.Marshal(in)
	digest := sha256.Sum256(raw)
	// Determine the need for evidence under the credential and selection locks.
	// Replays, exact saved bindings and restoring the default never need a lookup.
	directoryProvider := ""
	check := func(ctx context.Context) error {
		if err := authorize(ctx); err != nil {
			return err
		}
		if directoryProvider != "" && (checkDirectory == nil || !checkDirectory(ctx, directoryProvider)) {
			return ErrConflict
		}
		return nil
	}
	return s.Writer.Publish(ctx, Command{Scope: scope, ActorID: actor, Key: key, Fingerprint: hex.EncodeToString(digest[:]), AuthorizeWrite: check, Input: Input{ExpectedRevision: in.ExpectedRevision}}, func(tx CredentialReader, _ string) (Payload, error) {
		r, ok := tx.(interface {
			CurrentReader
			LockRegisteredChatCredential(context.Context, string, string) (credential.Registration, credential.Metadata, error)
		})
		if !ok {
			return Payload{}, ErrUnavailable
		}
		var active *registeredChatBinding
		if !in.UseDefault {
			reg, meta, err := r.LockRegisteredChatCredential(ctx, org, in.ConnectionID)
			if err != nil {
				return Payload{}, err
			}
			if meta.Revision != in.ExpectedCredentialRevision {
				return Payload{}, ErrConflict
			}
			b, err := s.registeredChatBindingFor(org, *in.RegisteredChatProfile, reg, meta)
			if err != nil {
				return Payload{}, err
			}
			active = &b
		}
		current, err := r.Current(ctx, scope)
		var old []registeredChatBinding
		if err == nil {
			saved, e := readRegisteredChat(current, org)
			if e != nil {
				return Payload{}, e
			}
			old = slices.Clone(saved.Models)
		} else if !errors.Is(err, ErrNotFound) {
			return Payload{}, err
		}
		if active == nil {
			if len(old) == 0 {
				return Payload{}, ErrConflict
			}
			return Payload{RegisteredPlainChat: &RegisteredPlainChat{Models: old, UseDefault: true}}, nil
		}
		if active.ProviderID == "openai-compatible" && !slices.Contains(old, *active) {
			directoryProvider = active.ProviderID
		}
		if active.Protocol == PlainChatCompletions && active.ProviderID == "openai" {
			savedLegacy := slices.ContainsFunc(old, func(m registeredChatBinding) bool {
				return m.RegisteredChatProfile == active.RegisteredChatProfile && m.ProviderID == active.ProviderID && m.EndpointDigest == active.EndpointDigest
			})
			legacyCapability := ValidRegisteredOfficialResponsesModels(s.OfficialResponsesModels) &&
				slices.ContainsFunc(s.OfficialResponsesModels, func(m RegisteredOfficialResponsesModel) bool {
					return m.Model == active.Model && m.ChatCompletions
				})
			staleResponse := slices.ContainsFunc(old, func(m registeredChatBinding) bool {
				return m.Protocol == PlainChatResponses && m.ConnectionID == active.ConnectionID && m.Model == active.Model &&
					(!s.responsesEvidenceCurrent(m) || !sameRegisteredCredential(m, *active))
			})
			// A downgrade of a known stale Responses binding requires an existing
			// legacy selection for this exact still-authorized endpoint and key
			// generation. Independent old-only registrations retain their contract.
			if staleResponse && !slices.Contains(old, *active) {
				return Payload{}, ErrConflict
			}
			if !savedLegacy && !legacyCapability {
				if !s.officialDirectoryEnabled() {
					return Payload{}, ErrConflict
				}
				directoryProvider = active.ProviderID
			}
		}
		idx := slices.IndexFunc(old, func(m registeredChatBinding) bool { return m.RegisteredChatProfile == active.RegisteredChatProfile })
		if idx >= 0 {
			old[idx] = *active
		} else {
			if len(old) >= maxRegisteredChatProfiles {
				return Payload{}, ErrConflict
			}
			old = append(old, *active)
		}
		// Publish validates authorization and the route CAS again while still
		// holding the same transaction-scoped channel lock.
		return Payload{RegisteredPlainChat: &RegisteredPlainChat{Active: active, Models: old}}, nil
	})
}

func (s *RegisteredChatSettings) Receipt(ctx context.Context, org, actor, key string) (Revision, RegisteredChatSelection, error) {
	if !s.Enabled(org) {
		return Revision{}, RegisteredChatSelection{}, ErrNotFound
	}
	r, err := s.Writer.Receipt(ctx, RegisteredPlainChatScope(org), key)
	if err != nil {
		return Revision{}, RegisteredChatSelection{}, err
	}
	if r.ActorID != actor || r.Key != key {
		return Revision{}, RegisteredChatSelection{}, ErrNotFound
	}
	saved, err := readRegisteredChat(r, org)
	if err != nil {
		return Revision{}, RegisteredChatSelection{}, err
	}
	if saved.Active == nil {
		return r, RegisteredChatSelection{UseDefault: true}, nil
	}
	return r, RegisteredChatSelection{RegisteredChatProfile: &saved.Active.RegisteredChatProfile}, nil
}
