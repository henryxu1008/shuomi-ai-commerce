package routeconfiguration

import (
	"context"
	"errors"
	"slices"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// A platform account first shipped as OpenAI Mini keeps its historical
// publication intact. The same official connection can now own real Responses
// text models. They share the credential, authorization and management UI,
// not the previous publication's identity, price or billing qualification.
type PlatformRegisteredTextView struct {
	EnterpriseOrganizations *[]string             `json:"enterpriseOrganizations,omitempty"`
	Revision                string                `json:"revision"`
	Models                  []d.PlatformTextModel `json:"models"`
	Unavailable             bool                  `json:"unavailable,omitempty"`
}

func officialAdditionalTextConnection(row credential.ManagedConnection) bool {
	return row.Registration != nil && row.Registration.Template == credential.OfficialMiniTemplate &&
		row.OrganizationID == credential.PlatformOwner && row.Registration.OrganizationID == credential.PlatformOwner &&
		row.Registration.ConnectionID == row.ConnectionID && credential.IsRegisteredConnection(row.ConnectionID) &&
		row.Provider == "openai" && row.Channel == credential.OfficialOpenAIChannel &&
		row.BaseURL == credential.OfficialOpenAIBaseURL && row.Region == "global"
}

func (s *PlatformChannels) hasOpenAIEnterpriseChannel(conn string) bool {
	target := s.FixedMiniPurposes
	return s.TextTests != nil && s.TextTests.cfg.OpenAIEnterpriseText && target != nil && target.Valid() && (target.ConnectionID == conn || s.TextTests.cfg.UnifiedText)
}
func (s *PlatformChannels) openAIEnterpriseAccount(conn string, rev int64) bool {
	return s.hasOpenAIEnterpriseChannel(conn) && (s.TextTests.cfg.UnifiedText || s.FixedMiniPurposes.CredentialRevision == rev &&
		slices.Contains(s.TextTests.cfg.Accounts, TextTestAccount{ConnectionID: conn, Provider: "openai", CredentialRevision: rev}))
}

func (s *PlatformChannels) registeredTextView(ctx context.Context, row credential.ManagedConnection) *PlatformRegisteredTextView {
	preset := row.Registration != nil && s.presetEnabled(row.Registration.Template)
	if !preset && !officialAdditionalTextConnection(row) {
		return nil
	}
	out := &PlatformRegisteredTextView{Revision: d.NoRevision, Models: []d.PlatformTextModel{}}
	if preset || s.hasOpenAIEnterpriseChannel(row.ConnectionID) {
		orgs := []string{}
		if (preset && s.textProvider(row) != nil || !preset && s.openAIEnterpriseAccount(row.ConnectionID, row.Revision)) && row.Enabled && row.KeyPresent {
			now := s.Catalog.now()
			if !now.Before(s.TextTests.cfg.From) && now.Before(s.TextTests.cfg.Until) {
				orgs = append(orgs, s.FixedMiniPurposes.OrganizationID)
			}
		}
		out.EnterpriseOrganizations = &orgs
	}
	release, rev, err := readPlatformChannelInScope(ctx, s.Reader, row.ConnectionID, true)
	if errors.Is(err, d.ErrNotFound) {
		return out
	}
	if err != nil {
		out.Unavailable = true
		return out
	}
	out.Revision, out.Models = rev, release.TextModels
	return out
}

// The new publication is explicitly addressed. A regular legacy receipt never
// searches the second scope, even if an unrelated request key matches.
func (s *PlatformChannels) RegisteredTextReceipt(ctx context.Context, connection, actor, key string) (d.Revision, error) {
	if !credential.IsRegisteredConnection(connection) || !d.ValidFact(actor, 128) || !d.ValidFact(key, 128) {
		return d.Revision{}, d.ErrInvalid
	}
	scope := d.PlatformRegisteredTextScope(connection)
	r, err := s.Writer.Receipt(ctx, scope, key)
	if err != nil {
		return d.Revision{}, err
	}
	p := r.Payload.PlatformChannel
	if r.ActorID != actor || r.Scope != scope || p == nil || p.Validate(connection) != nil || len(p.TextModels) == 0 || r.Payload.PlatformRegisteredTextCredentialRevision <= 0 {
		return d.Revision{}, d.ErrNotFound
	}
	return r, nil
}

// Price association and enterprise access use the existing publication and
// qualification transaction, with the live platform-maintainer permission
// checked again after the mutation.
func (s *PlatformChannels) PublishRegisteredText(ctx context.Context, actor, key string, in PlatformPublishInput, authorize func(context.Context) bool) (d.Revision, error) {
	if !in.RegisteredText || in.TextModel == nil || in.ModelAction != "" || in.CapabilityProfile != "" || in.ExpectedConnectionRevision <= 0 {
		return d.Revision{}, d.ErrInvalid
	}
	if authorize == nil || !authorize(ctx) {
		return d.Revision{}, ErrModelQueryForbidden
	}
	return s.publish(ctx, actor, key, in, authorize)
}
