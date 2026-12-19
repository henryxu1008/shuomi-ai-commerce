package channelcredential

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// ManagementWriter deliberately has no Resolve method. The browser management
// consumer shares the original owner without obtaining an execution secret reader.
type ManagementWriter interface {
	Publish(context.Context, Command) (Metadata, error)
	Receipt(context.Context, string, string, string) (Metadata, error)
}

type ManagedModel struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Model    string `json:"model"`
	Category string `json:"category"`
}

// ConnectionDefinition is trusted server input, never an HTTP request DTO.
type ConnectionDefinition struct {
	OrganizationID, ConnectionID, Provider, Channel, Region, BaseURL string
	Models                                                           []ManagedModel
}

// ManagedConnection is a response whitelist. Neither the encrypted row nor
// the internal provision command can be serialized through this contract.
type ManagedConnection struct {
	OrganizationID string         `json:"organizationId"`
	ConnectionID   string         `json:"connectionId"`
	Provider       string         `json:"provider"`
	Channel        string         `json:"channel"`
	Region         string         `json:"region"`
	Account        string         `json:"account"`
	Revision       int64          `json:"revision,string"`
	Enabled        bool           `json:"enabled"`
	KeyPresent     bool           `json:"keyPresent"`
	ReadOnly       bool           `json:"readOnly,omitempty"`
	Models         []ManagedModel `json:"models"`
	Registration   *Registration  `json:"registration,omitempty"`
	BaseURL        string         `json:"baseUrl,omitempty"`
}

type ManagementInput struct {
	Action           string `json:"action"`
	ExpectedRevision int64  `json:"expectedRevision,string"`
	ExpectedMemberID string `json:"expectedMemberId,omitempty"`
	Account          string `json:"account,omitempty"`
	APIKey           string `json:"apiKey,omitempty"`
}

type ManagementResult struct {
	OrganizationID   string            `json:"organizationId"`
	ActorID          string            `json:"actorId"`
	RequestKey       string            `json:"requestKey"`
	ConnectionID     string            `json:"connectionId"`
	ExpectedRevision int64             `json:"expectedRevision,string"`
	Action           string            `json:"action"`
	Connection       ManagedConnection `json:"connection"`
}

type Management struct {
	reader                 MetadataReader
	writer                 ManagementWriter
	connections            []ConnectionDefinition
	registrations          RegistrationReader
	registrationWriter     RegistrationWriter
	presetScopes           map[PresetRegistrationScope]struct{}
	enterpriseCatalogOwner string
}

// WithRegistrations connects only the existing bounded read and write ports.
func (m *Management) WithRegistrations(reader RegistrationReader, writer RegistrationWriter) *Management {
	copy := *m
	copy.registrations, copy.registrationWriter = reader, writer
	copy.presetScopes = nil
	copy.enterpriseCatalogOwner = ""
	return &copy
}

func (m *Management) CanRegister() bool {
	return m != nil && m.registrations != nil && m.registrationWriter != nil
}

// PresetRegistrationScope is trusted runtime input, never a request field.
// It enables only new credential storage, not model selection or execution.
type PresetRegistrationScope struct {
	OrganizationID, Template string
}

// WithPresetRegistrationScopes returns a copy. Installer readiness and exact
// scopes must both come from trusted application wiring, never browser input.
func (m *Management) WithPresetRegistrationScopes(schemaReady bool, scopes []PresetRegistrationScope) (*Management, error) {
	if m == nil || len(scopes) > 0 && (!schemaReady || !m.CanRegister()) {
		return nil, ErrUnavailable
	}
	next := make(map[PresetRegistrationScope]struct{}, len(scopes))
	for _, scope := range scopes {
		_, known := providerpreset.Lookup(scope.Template)
		if !known || !ValidID(scope.OrganizationID) {
			return nil, ErrInvalid
		}
		next[scope] = struct{}{}
	}
	copy := *m
	copy.presetScopes = next
	return &copy, nil
}

// WithPlatformTextSetupScopes uses an independent platform-only schema group.
// It cannot enable an existing Responses template or grant execution.
func (m *Management) WithPlatformTextSetupScopes(schemaReady bool, templates []string) (*Management, error) {
	if m == nil || len(templates) > 0 && (!schemaReady || !m.CanRegister()) {
		return nil, ErrUnavailable
	}
	next := make(map[PresetRegistrationScope]struct{}, len(m.presetScopes)+len(templates))
	for key := range m.presetScopes {
		next[key] = struct{}{}
	}
	for _, template := range templates {
		scope := PresetRegistrationScope{PlatformOwner, template}
		if _, duplicate := next[scope]; duplicate || !providerpreset.IsPlatformTextSetup(template) {
			return nil, ErrInvalid
		}
		next[scope] = struct{}{}
	}
	out := *m
	out.presetScopes = next
	return &out, nil
}

// CanRegisterPreset is the same gate used by create and future template
// projection. CanRegister alone must not imply preset availability.
func (m *Management) CanRegisterPreset(org, template string) bool {
	if !m.CanRegister() {
		return false
	}
	_, allowed := m.presetScopes[PresetRegistrationScope{org, template}]
	return allowed
}

// WithEnterpriseBailianCatalogOwner admits mutation for exactly one current
// enterprise. Its account and historical receipts remain readable without it.
func (m *Management) WithEnterpriseBailianCatalogOwner(schemaReady bool, org string) (*Management, error) {
	if !m.CanRegister() || !schemaReady || !ValidID(org) || org == PlatformOwner {
		return nil, ErrUnavailable
	}
	out := *m
	out.enterpriseCatalogOwner = org
	return &out, nil
}

func (m *Management) CanRegisterEnterpriseBailian(org string) bool {
	return m.CanRegister() && ValidID(org) && m.enterpriseCatalogOwner == org
}

func (m *Management) enterpriseBailianReadOnly(r Registration) bool {
	return r.Template == EnterpriseBailianCatalog && !m.CanRegisterEnterpriseBailian(r.OrganizationID)
}

func (m *Management) CreateRegistration(ctx context.Context, org, actor, key string, input RegistrationInput) (RegistrationResult, error) {
	if !m.CanRegister() {
		return RegistrationResult{}, ErrUnavailable
	}
	catalogOwner := ""
	if input.Template == EnterpriseBailianCatalog {
		if !m.CanRegisterEnterpriseBailian(org) {
			return RegistrationResult{}, ErrUnavailable
		}
		catalogOwner = org
	}
	scope := PresetRegistrationScope{}
	preset := providerpreset.IsCredentialSetup(input.Template)
	if preset {
		if !m.CanRegisterPreset(org, input.Template) {
			return RegistrationResult{}, ErrUnavailable
		}
		scope = PresetRegistrationScope{org, input.Template}
	}
	command, err := newRegistrationCommand(org, actor, key, input, scope, catalogOwner)
	if err != nil {
		return RegistrationResult{}, err
	}
	result, err := m.registrationWriter.CreateRegistration(ctx, command)
	if err == nil && preset && (result.Registration != command.Registration || !result.PresetIdentityValid()) {
		return RegistrationResult{}, ErrOutcomeUnknown
	}
	return result, err
}

func (m *Management) RegistrationReceipt(ctx context.Context, org, actor, key string) (RegistrationResult, error) {
	if !m.CanRegister() {
		return RegistrationResult{}, ErrUnavailable
	}
	result, err := m.registrationWriter.RegistrationReceipt(ctx, org, actor, key)
	if err != nil {
		return RegistrationResult{}, err
	}
	if !result.PresetIdentityValid() {
		return RegistrationResult{}, ErrUnavailable
	}
	if providerpreset.IsCredentialSetup(result.Registration.Template) &&
		(result.Registration.OrganizationID != org || !ValidID(actor) || !ValidID(key) ||
			result.Registration.ConnectionID != aicapability.ScopedCommandID("uc-", "create-channel-v1", org, actor, key)) {
		return RegistrationResult{}, ErrUnavailable
	}
	return result, nil
}

func (m *Management) RenameRegistration(ctx context.Context, command RenameRegistrationCommand) (Registration, error) {
	if !m.CanRegister() {
		return Registration{}, ErrUnavailable
	}
	r, err := m.registrations.Registration(ctx, command.OrganizationID, command.ConnectionID)
	if err != nil {
		return Registration{}, err
	}
	if r.OrganizationID != command.OrganizationID || r.ConnectionID != command.ConnectionID {
		return Registration{}, ErrNotFound
	}
	if m.enterpriseBailianReadOnly(r) {
		return Registration{}, ErrUnavailable
	}
	return m.registrationWriter.RenameRegistration(ctx, command)
}

func (m *Management) RenameReceipt(ctx context.Context, org, actor, key string) (Registration, error) {
	if !m.CanRegister() {
		return Registration{}, ErrUnavailable
	}
	return m.registrationWriter.RenameReceipt(ctx, org, actor, key)
}

func NewManagement(reader MetadataReader, writer ManagementWriter, definitions []ConnectionDefinition) (*Management, error) {
	if reader == nil || len(definitions) > 128 {
		return nil, ErrUnavailable
	}
	m := &Management{reader: reader, writer: writer, connections: []ConnectionDefinition{}}
	seen := map[string]bool{}
	modelCount := 0
	for _, d := range definitions {
		for _, s := range []string{d.OrganizationID, d.ConnectionID, d.Provider, d.Channel, d.Region} {
			if !ValidID(s) {
				return nil, ErrInvalid
			}
		}
		if strings.HasPrefix(d.ConnectionID, "uc-") {
			return nil, ErrInvalid
		}
		if d.BaseURL != "" && !ValidOrigin(d.BaseURL) {
			return nil, ErrInvalid
		}
		key := d.OrganizationID + "\x00" + d.ConnectionID
		if seen[key] {
			return nil, ErrInvalid
		}
		seen[key] = true
		d.Models = append([]ManagedModel{}, d.Models...)
		modelCount += len(d.Models)
		if modelCount > 128 {
			return nil, ErrInvalid
		}
		for _, model := range d.Models {
			if !ValidID(model.ID) || !ValidID(model.Version) || !ValidID(model.Model) || (model.Category != "text" && model.Category != "multimodal" && model.Category != "image-generation") {
				return nil, ErrInvalid
			}
		}
		m.connections = append(m.connections, d)
	}
	sort.Slice(m.connections, func(i, j int) bool {
		a, b := m.connections[i], m.connections[j]
		return a.OrganizationID < b.OrganizationID || a.OrganizationID == b.OrganizationID && a.ConnectionID < b.ConnectionID
	})
	return m, nil
}

func (m *Management) CanManage() bool { return m != nil && m.writer != nil }

func publicConnection(v Metadata, models []ManagedModel) ManagedConnection {
	return ManagedConnection{OrganizationID: v.OrganizationID, ConnectionID: v.ConnectionID, Provider: v.Provider, Channel: v.Channel, Region: v.Region, Account: v.Account, Revision: v.Revision, Enabled: v.Enabled, KeyPresent: v.KeyPresent, Models: append([]ManagedModel{}, models...)}
}

func (m *Management) List(ctx context.Context, org string) ([]ManagedConnection, error) {
	if m == nil || ctx == nil || ctx.Err() != nil || !ValidID(org) {
		return nil, ErrUnavailable
	}
	out := []ManagedConnection{}
	for _, d := range m.connections {
		if d.OrganizationID != org {
			continue
		}
		v, e := m.reader.Metadata(ctx, org, d.ConnectionID)
		if errors.Is(e, ErrNotFound) {
			v = Metadata{OrganizationID: org, ConnectionID: d.ConnectionID, Provider: d.Provider, Channel: d.Channel, Region: d.Region}
		} else if e != nil {
			return nil, ErrUnavailable
		}
		if v.OrganizationID != org || v.ConnectionID != d.ConnectionID {
			return nil, ErrUnavailable
		}
		connection := publicConnection(v, d.Models)
		connection.ReadOnly = d.BaseURL == ""
		out = append(out, connection)
	}
	return out, nil
}

func (m *Management) RegisteredConnections(ctx context.Context, org string) ([]ManagedConnection, error) {
	if m == nil || ctx == nil || ctx.Err() != nil || !ValidID(org) {
		return nil, ErrUnavailable
	}
	out := []ManagedConnection{}
	if m.registrations == nil {
		return out, nil
	}
	registrations, err := m.registrations.Registrations(ctx, org)
	if err != nil {
		return nil, err
	}
	for _, registration := range registrations {
		if registration.OrganizationID != org || !IsRegisteredConnection(registration.ConnectionID) {
			return nil, ErrUnavailable
		}
		metadata, err := m.reader.Metadata(ctx, org, registration.ConnectionID)
		if err != nil || metadata.OrganizationID != org || metadata.ConnectionID != registration.ConnectionID {
			return nil, ErrUnavailable
		}
		if !registration.matchesPresetMetadata(metadata) {
			return nil, ErrUnavailable
		}
		if registration.Template == EnterpriseBailianCatalog && !registration.Matches(metadata) {
			return nil, ErrUnavailable
		}
		c := NewRegistrationResult(registration, metadata).Connection
		c.ReadOnly = m.enterpriseBailianReadOnly(registration)
		out = append(out, c)
	}
	return out, nil
}

func (m *Management) Publish(ctx context.Context, org, actor, id, key string, input ManagementInput) (ManagementResult, error) {
	if m == nil || ctx == nil || ctx.Err() != nil || m.writer == nil {
		return ManagementResult{}, ErrUnavailable
	}
	for _, s := range []string{org, actor, id, key} {
		if !ValidID(s) {
			return ManagementResult{}, ErrInvalid
		}
	}
	if input.Action != "set-key" && input.Action != "disable" || input.ExpectedRevision < 0 || input.ExpectedRevision >= 1<<62 || input.Action == "disable" && (input.APIKey != "" || input.Account != "") {
		return ManagementResult{}, ErrInvalid
	}
	var definition *ConnectionDefinition
	var registered *Registration
	for i := range m.connections {
		if m.connections[i].OrganizationID == org && m.connections[i].ConnectionID == id {
			definition = &m.connections[i]
			break
		}
	}
	if IsRegisteredConnection(id) && m.registrations != nil {
		r, err := m.registrations.Registration(ctx, org, id)
		if err != nil {
			return ManagementResult{}, err
		}
		v, err := m.reader.Metadata(ctx, org, id)
		if err != nil {
			return ManagementResult{}, err
		}
		if r.OrganizationID != org || r.ConnectionID != id || v.OrganizationID != org || v.ConnectionID != id {
			return ManagementResult{}, ErrNotFound
		}
		if r.Template == EnterpriseBailianCatalog && (m.enterpriseBailianReadOnly(r) || !r.Matches(v)) {
			return ManagementResult{}, ErrUnavailable
		}
		if !r.matchesPresetMetadata(v) {
			return ManagementResult{}, ErrUnavailable
		}
		if providerpreset.IsCredentialSetup(r.Template) && input.Action == "set-key" {
			if !m.CanRegisterPreset(org, r.Template) {
				return ManagementResult{}, ErrUnavailable
			}
			if !validPresetSecret(input.APIKey) {
				return ManagementResult{}, ErrInvalid
			}
		}
		registered = &r
		definition = &ConnectionDefinition{OrganizationID: org, ConnectionID: id, Provider: v.Provider, Channel: v.Channel, Region: v.Region, BaseURL: v.BaseURL}
	}
	if definition == nil {
		return ManagementResult{}, ErrNotFound
	}
	d := *definition
	if d.BaseURL == "" {
		return ManagementResult{}, ErrUnavailable
	}
	current, e := m.reader.Metadata(ctx, org, id)
	if e != nil && !errors.Is(e, ErrNotFound) {
		return ManagementResult{}, ErrUnavailable
	}
	account := input.Account
	if registered != nil && !registered.matchesPresetMetadata(current) {
		return ManagementResult{}, ErrUnavailable
	}
	if e == nil {
		if current.OrganizationID != org || current.ConnectionID != id || current.Provider != d.Provider || current.Channel != d.Channel || current.Region != d.Region || current.BaseURL != d.BaseURL || account != "" && account != current.Account {
			return ManagementResult{}, ErrConflict
		}
		account = current.Account
	}
	command := Command{OrganizationID: org, ActorID: actor, Key: key, ConnectionID: id, ExpectedRevision: input.ExpectedRevision, Provider: d.Provider, Channel: d.Channel, Region: d.Region, BaseURL: d.BaseURL, Account: account, Secret: input.APIKey, Enabled: input.Action == "set-key"}
	if command.Validate() != nil {
		return ManagementResult{}, ErrInvalid
	}
	v, e := m.writer.Publish(ctx, command)
	if e != nil {
		return ManagementResult{}, e
	}
	if registered != nil {
		// Frozen replays omit BaseURL in Metadata by design. Reconstruct only
		// from the canonical preset and verify the original identity digest.
		v = presetReceiptMetadata(v)
		if !registered.matchesPresetMetadata(v) {
			return ManagementResult{}, ErrOutcomeUnknown
		}
	}

	return managementResult(org, actor, id, key, v)
}

func managementResult(org, actor, id, key string, v Metadata) (ManagementResult, error) {
	if v.OrganizationID != org || v.ConnectionID != id || v.Revision < 1 || !v.KeyPresent {
		return ManagementResult{}, ErrUnavailable
	}
	action := "disable"
	if v.Enabled {
		action = "set-key"
	}
	return ManagementResult{OrganizationID: org, ActorID: actor, ConnectionID: id, RequestKey: key, ExpectedRevision: v.Revision - 1, Action: action, Connection: publicConnection(v, nil)}, nil
}

func (m *Management) Receipt(ctx context.Context, org, actor, id, key string) (ManagementResult, error) {
	if m == nil || ctx == nil || ctx.Err() != nil || m.writer == nil {
		return ManagementResult{}, ErrUnavailable
	}
	for _, s := range []string{org, actor, id, key} {
		if !ValidID(s) {
			return ManagementResult{}, ErrInvalid
		}
	}
	v, e := m.writer.Receipt(ctx, org, actor, key)
	if e != nil {
		return ManagementResult{}, e
	}
	if v.OrganizationID != org || v.ConnectionID != id {
		return ManagementResult{}, ErrNotFound
	}
	// The receipt is frozen original metadata. Do not hydrate from the current
	// connection, definitions, Key, default selection, or a provider request.
	if providerpreset.IsCredentialSetup(v.Channel) {
		v = presetReceiptMetadata(v)
		r := Registration{OrganizationID: org, ConnectionID: id, Template: v.Channel}
		if !r.matchesPresetMetadata(v) {
			return ManagementResult{}, ErrUnavailable
		}
	}

	return managementResult(org, actor, id, key, v)
}

func presetReceiptMetadata(v Metadata) Metadata {
	if p, ok := providerpreset.Lookup(v.Channel); ok && v.BaseURL == "" {
		v.BaseURL = p.BaseURL()
	}
	return v
}
