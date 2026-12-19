package channelcredential

import (
	"context"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

const BraveWebSearchConnection = "brave-web-search-v1"

const (
	OfficialMiniTemplate     = "openai-mini-v1"
	CompatibleMiniTemplate   = "openai-compatible-mini-v1"
	OfficialOpenAIBaseURL    = "https://api.openai.com/v1"
	OfficialOpenAIChannel    = "openai-direct"
	CompatibleOpenAIChannel  = "openai-compatible"
	OpenAIResponsesTemplate  = "openai-responses-v1"
	OpenAIResponsesModel     = "gpt-6.2-sol"
	BailianResponsesTemplate = "bailian-responses-v1"
	BailianResponsesChannel  = "bailian-responses"
	BailianResponsesProvider = "bailian"
	BailianResponsesRegion   = "cn-beijing"
	BailianResponsesModel    = "qwen4-max"
	GRSaiResponsesTemplate   = "grsai-responses-v1"
	GRSaiResponsesChannel    = "grsai-responses"
	GRSaiResponsesBaseURL    = "https://grsaiapi.com/v1"
	GRSaiImageTemplate       = "grsai-product-image-v1"
	GRSaiImageChannel        = "grsai-product-image"
	ToAPIsImageTemplate      = "toapis-product-image-v1"
	ToAPIsImageChannel       = "toapis-product-image"
)

// PlatformOwner is reserved for platform-owned channels, never an IdP organization.
const PlatformOwner = aicapability.PlatformChannelOwner
const PlatformGRSaiImageTemplate = "platform-grsai-product-image-v1"

type RegistrationInput struct {
	Template  string `json:"template"`
	Name      string `json:"name"`
	BaseURL   string `json:"baseUrl,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Account   string `json:"account,omitempty"`
	APIKey    string `json:"apiKey"`
}

type Registration struct {
	OrganizationID string `json:"organizationId"`
	ConnectionID   string `json:"connectionId"`
	Template       string `json:"template"`
	Name           string `json:"name"`
	Revision       int64  `json:"revision,string"`
}

type RegistrationCommand struct {
	Command
	Registration           Registration
	presetScope            PresetRegistrationScope
	enterpriseCatalogOwner string
}

type RegistrationResult struct {
	Registration Registration      `json:"registration"`
	Connection   ManagedConnection `json:"connection"`
}

type RegistrationReader interface {
	Registration(context.Context, string, string) (Registration, error)
	Registrations(context.Context, string) ([]Registration, error)
}

type RegistrationWriter interface {
	CreateRegistration(context.Context, RegistrationCommand) (RegistrationResult, error)
	RegistrationReceipt(context.Context, string, string, string) (RegistrationResult, error)
	RenameRegistration(context.Context, RenameRegistrationCommand) (Registration, error)
	RenameReceipt(context.Context, string, string, string) (Registration, error)
}

type RenameRegistrationInput struct {
	Name             string `json:"name"`
	ExpectedRevision int64  `json:"expectedRevision,string"`
}

type RenameRegistrationCommand struct {
	OrganizationID, ActorID, RequestKey, ConnectionID string
	Input                                             RenameRegistrationInput
}

func NewRegistrationResult(registration Registration, metadata Metadata) RegistrationResult {
	connection := publicConnection(metadata, nil)
	connection.Registration = &registration
	connection.BaseURL = metadata.BaseURL
	return RegistrationResult{Registration: registration, Connection: connection}
}

func (cmd RegistrationCommand) Validate() error {
	input := RegistrationInput{
		Template: cmd.Registration.Template, Name: cmd.Registration.Name,
		Account: cmd.Account, APIKey: cmd.Secret,
	}
	if input.Template == CompatibleMiniTemplate || input.Template == BailianResponsesTemplate || input.Template == providerpreset.PlatformBailianTextSetup ||
		input.Template == GRSaiImageTemplate && cmd.BaseURL == aicapability.GRSaiProductImageChinaBaseURL {
		input.BaseURL = cmd.BaseURL
	}
	if input.Template == EnterpriseBailianCatalog {
		input.Workspace = enterpriseBailianWorkspace(cmd.BaseURL)
	}
	expected, err := newRegistrationCommand(cmd.OrganizationID, cmd.ActorID, cmd.Key, input, cmd.presetScope, cmd.enterpriseCatalogOwner)
	if err != nil || expected != cmd {
		return ErrInvalid
	}
	return nil
}

func IsRegisteredConnection(id string) bool {
	return aicapability.IsScopedCommandID("uc-", id)
}

func NewRegistrationCommand(org, actor, key string, input RegistrationInput) (RegistrationCommand, error) {
	return newRegistrationCommand(org, actor, key, input, PresetRegistrationScope{}, "")
}

func newRegistrationCommand(org, actor, key string, input RegistrationInput, scope PresetRegistrationScope, enterpriseCatalogOwner string) (RegistrationCommand, error) {
	preset := providerpreset.IsCredentialSetup(input.Template)
	if preset {
		if providerpreset.IsPlatformTextSetup(input.Template) && org != PlatformOwner || scope != (PresetRegistrationScope{OrganizationID: org, Template: input.Template}) ||
			!validPresetSecret(input.APIKey) {
			return RegistrationCommand{}, ErrInvalid
		}
	} else if scope != (PresetRegistrationScope{}) {

		return RegistrationCommand{}, ErrInvalid
	}
	if input.Template == EnterpriseBailianCatalog && (enterpriseCatalogOwner != org || org == PlatformOwner) ||
		input.Template != EnterpriseBailianCatalog && enterpriseCatalogOwner != "" {
		return RegistrationCommand{}, ErrInvalid
	}
	if !ValidID(org) || !ValidID(actor) || !ValidID(key) || !ValidID(input.Name) {
		return RegistrationCommand{}, ErrInvalid
	}
	id := aicapability.ScopedCommandID("uc-", "create-channel-v1", org, actor, key)
	target, err := registrationEndpoint(org, input)
	if err != nil {
		return RegistrationCommand{}, err
	}
	account := input.Account
	if account == "" {
		account = "default"
	}
	cmd := Command{OrganizationID: org, ActorID: actor, Key: key, ConnectionID: id,
		Provider: target.provider, Channel: target.channel, Account: account, Region: target.region,
		BaseURL: target.base, Secret: input.APIKey, Enabled: true}
	if err := cmd.Validate(); err != nil {
		return RegistrationCommand{}, err
	}
	return RegistrationCommand{
		Command:                cmd,
		presetScope:            scope,
		enterpriseCatalogOwner: enterpriseCatalogOwner,
		Registration: Registration{OrganizationID: org, ConnectionID: id, Template: input.Template,
			Name: input.Name, Revision: 1},
	}, nil
}

func validPresetSecret(secret string) bool {
	return utf8.ValidString(secret) && strings.IndexFunc(secret, unicode.IsControl) < 0
}

var bailianResponsesHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.cn-beijing\.maas\.aliyuncs\.com$`)

// BailianResponsesBaseURL canonicalizes the Beijing workspace address used by
// the registered channel. Every request uses the canonical Responses base.
func BailianResponsesBaseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !ValidOrigin(raw) || u.Scheme != "https" ||
		strings.ContainsAny(raw, "?#%\\") || u.User != nil || u.Opaque != "" ||
		u.Host != u.Hostname() || !bailianResponsesHost.MatchString(u.Host) {
		return ""
	}
	const basePath = "/compatible-mode/v1"
	switch u.Path {
	case "", "/", basePath, basePath + "/":
		return "https://" + u.Host + basePath
	default:
		return ""
	}
}

// CompatibleBaseURL checks the fixed Chat Completions template's URL shape.
// The transport separately qualifies every resolved address at dial time.
func CompatibleBaseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !ValidOrigin(raw) || u.Scheme != "https" || u.ForceQuery ||
		strings.ContainsAny(raw, "?#\\%") || u.Port() != "" && u.Port() != "443" ||
		u.Path != "/v1" && u.Path != "/v1/" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if addr, err := netip.ParseAddr(host); err == nil {
		if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.Is4In6() || addr.Zone() != "" {
			return ""
		}
		if addr.Is6() {
			host = "[" + addr.String() + "]"
		}
	} else if !validPublicDNSName(host) {
		return ""
	}
	return "https://" + host + "/v1"
}

func validPublicDNSName(host string) bool {
	if !strings.Contains(host, ".") || len(host) > 253 ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}

type registrationTarget struct{ base, channel, provider, region string }

// Matches verifies a persisted connection against the same endpoint rules used at creation.
func (r Registration) Matches(m Metadata) bool {
	if !IsRegisteredConnection(m.ConnectionID) || r.OrganizationID != m.OrganizationID || r.ConnectionID != m.ConnectionID || m != m.WithIdentity() {
		return false
	}
	input := RegistrationInput{Template: r.Template}
	if input.Template == CompatibleMiniTemplate || input.Template == BailianResponsesTemplate || input.Template == providerpreset.PlatformBailianTextSetup ||
		input.Template == GRSaiImageTemplate && m.BaseURL == aicapability.GRSaiProductImageChinaBaseURL {
		input.BaseURL = m.BaseURL
	}
	if r.Template == EnterpriseBailianCatalog {
		input.Workspace = enterpriseBailianWorkspace(m.BaseURL)
	}
	target, err := registrationEndpoint(m.OrganizationID, input)
	return err == nil && target == (registrationTarget{m.BaseURL, m.Channel, m.Provider, m.Region})
}

func registrationEndpoint(org string, input RegistrationInput) (registrationTarget, error) {
	base, channel := OfficialOpenAIBaseURL, OfficialOpenAIChannel
	provider, region := "openai", "global"
	if input.Template != EnterpriseBailianCatalog && input.Workspace != "" {
		return registrationTarget{}, ErrInvalid
	}
	switch input.Template {
	case EnterpriseBailianCatalog:
		base = EnterpriseBailianCatalogBase(input.Workspace)
		if org == PlatformOwner || base == "" || input.BaseURL != "" || input.Account != "" && input.Account != "default" {
			return registrationTarget{}, ErrInvalid
		}
		channel, provider, region = EnterpriseBailianCatalog, BailianResponsesProvider, BailianResponsesRegion
	case OfficialMiniTemplate:
		if input.BaseURL != "" {
			return registrationTarget{}, ErrInvalid
		}
	case CompatibleMiniTemplate:
		base, channel = CompatibleBaseURL(input.BaseURL), CompatibleOpenAIChannel
		if base == "" {
			return registrationTarget{}, ErrInvalid
		}
	case OpenAIResponsesTemplate:
		if org != PlatformOwner || input.BaseURL != "" {
			return registrationTarget{}, ErrInvalid
		}
	case BailianResponsesTemplate:
		base = BailianResponsesBaseURL(input.BaseURL)
		if org != PlatformOwner || base == "" {
			return registrationTarget{}, ErrInvalid
		}
		channel, provider, region = BailianResponsesChannel, BailianResponsesProvider, BailianResponsesRegion
	case GRSaiResponsesTemplate:
		if org != PlatformOwner || input.BaseURL != "" {
			return registrationTarget{}, ErrInvalid
		}
		base, channel, provider = GRSaiResponsesBaseURL, GRSaiResponsesChannel, "grsai"
	case PlatformGRSaiImageTemplate:
		if org != PlatformOwner || input.BaseURL != "" {
			return registrationTarget{}, ErrInvalid
		}
		base, channel, provider, region = aicapability.GRSaiProductImageChinaBaseURL, aicapability.GRSaiPlatformImageChannel, "grsai", "cn"
	case GRSaiImageTemplate:
		if org == PlatformOwner || input.BaseURL != "" && input.BaseURL != aicapability.GRSaiProductImageChinaBaseURL {
			return registrationTarget{}, ErrInvalid
		}
		base, channel, provider = aicapability.GRSaiProductImageBaseURL, GRSaiImageChannel, "grsai"
		if input.BaseURL != "" {
			base, region = input.BaseURL, aicapability.GRSaiProductImageRegion(input.BaseURL)
		}
	case ToAPIsImageTemplate:
		if input.BaseURL != "" || org == PlatformOwner {
			return registrationTarget{}, ErrInvalid
		}
		base, channel, provider = aicapability.ToAPIsProductImageBaseURL, ToAPIsImageChannel, aicapability.ToAPIsProductImageProvider
	case providerpreset.PlatformBailianTextSetup:
		base = BailianResponsesBaseURL(input.BaseURL)
		if org != PlatformOwner || base == "" {
			return registrationTarget{}, ErrInvalid
		}
		channel, provider, region = input.Template, BailianResponsesProvider, BailianResponsesRegion
	case providerpreset.PlatformGRSaiTextSetup:
		if org != PlatformOwner || input.BaseURL != "" {
			return registrationTarget{}, ErrInvalid
		}
		base, channel, provider = GRSaiResponsesBaseURL, input.Template, "grsai"
	default:
		p, ok := providerpreset.Lookup(input.Template)
		if !ok || input.BaseURL != "" {
			return registrationTarget{}, ErrInvalid
		}
		base, channel, provider, region = p.BaseURL(), input.Template, p.BillingService, p.Region
	}
	return registrationTarget{base, channel, provider, region}, nil
}

// matchesPresetMetadata applies the new exact binding only to preset-tagged
// records. It leaves existing registrations and their historical receipts alone.
func (r Registration) matchesPresetMetadata(m Metadata) bool {
	registeredPreset := providerpreset.IsCredentialSetup(r.Template)
	channelPreset := providerpreset.IsCredentialSetup(m.Channel)
	if !registeredPreset && !channelPreset {
		return true
	}
	return registeredPreset && channelPreset && r.Matches(m)
}

// PresetIdentityValid verifies a safe create result, including its nested
// registration and canonical endpoint. Non-preset results use the original
// validation contract of their existing caller.
func (r RegistrationResult) PresetIdentityValid() bool {
	c := r.Connection
	outerPreset := providerpreset.IsCredentialSetup(r.Registration.Template)
	channelPreset := providerpreset.IsCredentialSetup(c.Channel)
	innerPreset := false
	if c.Registration != nil {
		innerPreset = providerpreset.IsCredentialSetup(c.Registration.Template)
	}
	if !outerPreset && !channelPreset && !innerPreset {
		return true
	}
	if c.Registration == nil || *c.Registration != r.Registration || !ValidID(c.Account) || !c.Enabled || !c.KeyPresent ||
		c.Revision != 1 || r.Registration.Revision != 1 || len(c.Models) != 0 {
		return false
	}
	m := (Metadata{OrganizationID: c.OrganizationID, ConnectionID: c.ConnectionID, Provider: c.Provider, Channel: c.Channel,
		Region: c.Region, BaseURL: c.BaseURL, Account: c.Account, Revision: c.Revision, Enabled: c.Enabled, KeyPresent: c.KeyPresent}).WithIdentity()
	return r.Registration.matchesPresetMetadata(m)
}
