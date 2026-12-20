package routeconfiguration

import (
	"context"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

type PlatformTextProvider struct {
	Currency      string `json:"currency"`
	MaxCostMicros int64  `json:"maxCostMicros"`
}

func (c TextTestConfig) unifiedAccount(m credential.Metadata, now time.Time) bool {
	if !c.UnifiedText || !c.EnterpriseRates || now.Before(c.From) || !now.Before(c.Until) ||
		m.OrganizationID != credential.PlatformOwner || !credential.IsRegisteredConnection(m.ConnectionID) || !m.Enabled || !m.KeyPresent || m.Revision <= 0 || m != m.WithIdentity() {
		return false
	}
	switch m.Channel {
	case credential.OfficialOpenAIChannel:
		return c.OpenAIEnterpriseText && m.Provider == "openai" && m.Region == "global" && m.BaseURL == credential.OfficialOpenAIBaseURL
	case providerpreset.PlatformBailianTextSetup:
		return c.BailianEnterpriseText && m.Provider == "bailian" && m.Region == credential.BailianResponsesRegion && m.BaseURL != "" && credential.BailianResponsesBaseURL(m.BaseURL) == m.BaseURL
	}
	p, ok := providerpreset.PlatformTextProfile(m.Channel)
	return ok && m.Provider == p.BillingService && m.Region == p.Region && m.BaseURL == p.BaseURL()
}

func (s *PlatformChannels) PresetEnterpriseOrganization() string {
	if s.TextTests == nil || !s.TextTests.cfg.UnifiedText || s.FixedMiniPurposes == nil || !s.FixedMiniPurposes.Valid() {
		return ""
	}
	return s.FixedMiniPurposes.OrganizationID
}
func (s *PlatformChannels) presetEnabled(template string) bool {
	_, ok := providerpreset.PlatformTextProfile(template)
	return ok && s.PresetEnterpriseOrganization() != ""
}

func platformAccountMetadata(row credential.ManagedConnection) credential.Metadata {
	m := credential.Metadata{OrganizationID: row.OrganizationID, ConnectionID: row.ConnectionID, Provider: row.Provider, Account: row.Account, Channel: row.Channel, Region: row.Region, BaseURL: row.BaseURL, Revision: row.Revision, Enabled: row.Enabled, KeyPresent: row.KeyPresent}
	return m.WithIdentity()
}

func (s *PlatformChannels) textProvider(row credential.ManagedConnection) *PlatformTextProvider {
	if s.PresetEnterpriseOrganization() == "" || row.Registration == nil {
		return nil
	}
	reg := *row.Registration
	if reg.Template != credential.OfficialMiniTemplate && reg.Template != providerpreset.PlatformBailianTextSetup && !s.presetEnabled(reg.Template) {
		return nil
	}
	m := platformAccountMetadata(row)
	if !reg.Matches(m) || !s.TextTests.cfg.unifiedAccount(m, time.Now()) {
		return nil
	}
	return describeTextAccount(m)
}
func describeTextAccount(m credential.Metadata) *PlatformTextProvider {
	currency := "USD"
	if m.Provider == "bailian" || m.OwnedGRSaiImageAccount() {
		currency = "CNY"
	} else if p, ok := providerpreset.PlatformTextProfile(m.Channel); ok {
		currency = p.Currency
	}
	return &PlatformTextProvider{currency, ai.TextTestLimit(m.Provider, "")}
}

func (s *PlatformChannels) presetRegistration(ctx context.Context, tx d.CredentialReader, in PlatformPublishInput, rev string) (d.Payload, error) {
	if !in.RegisteredText || in.TextModel == nil || in.ModelAction != "" && (in.ModelAction != "register" || in.CapabilityProfile != providerpreset.PresetTextPolicy) {
		return d.Payload{}, d.ErrInvalid
	}
	conn := in.Channel.ConnectionID
	current, ok := tx.(priceTransaction)
	if !ok {
		return d.Payload{}, d.ErrUnavailable
	}
	reg, m, e := current.LockPlatformSettingsOrigin(ctx, conn)
	if e != nil || !s.presetEnabled(reg.Template) || m.ConnectionID != conn || m.Revision != in.ExpectedConnectionRevision || !reg.Matches(m) || reg.Template != m.Channel {
		return d.Payload{}, d.ErrConflict
	}
	if in.ModelAction == "register" {
		if !s.TextTests.cfg.unifiedAccount(m, time.Now()) {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
	} else {
		pub, _, err := readPlatformChannelInScope(ctx, current, conn, true)
		if err != nil {
			return d.Payload{}, d.ErrConflict
		}
		valid := false
		for _, item := range pub.TextModels {
			if item.Model == in.TextModel.Model && item.PriceID == in.TextModel.PriceID && item.PriceID != "" {
				valid = true
				break
			}
		}
		if !valid {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
	}
	return s.publishTextModel(ctx, tx, in, rev, providerpreset.PresetTextPolicy)
}

type presetSecretReader interface {
	ResolvePlatformPresetText(context.Context, string, string) (credential.Secret, error)
}
