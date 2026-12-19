package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

const BailianPlainChatDraftProfile = "bailian-plain-chat-draft-v1"

type PlatformBailianDraftView struct {
	Revision           string                       `json:"revision"`
	Models             []d.PlatformBailianChatDraft `json:"models"`
	CanRegister        bool                         `json:"canRegister"`
	DirectoryAvailable bool                         `json:"directoryAvailable,omitempty"`
	Unavailable        bool                         `json:"unavailable,omitempty"`
}

func registeredBailianDraftAccount(reg credential.Registration, m credential.Metadata, connection string) bool {
	return reg.OrganizationID == credential.PlatformOwner && reg.ConnectionID == connection &&
		reg.Template == providerpreset.PlatformBailianTextSetup && reg.Matches(m) &&
		m.Provider == credential.BailianResponsesProvider && m.Channel == providerpreset.PlatformBailianTextSetup && m.Region == credential.BailianResponsesRegion &&
		m.BaseURL != "" && credential.BailianResponsesBaseURL(m.BaseURL) == m.BaseURL
}

func bailianDraftsFromRevision(r d.Revision, connection string) (*d.PlatformBailianChatDrafts, error) {
	v := r.Payload.PlatformBailianChatDrafts
	if r.Scope != d.PlatformBailianChatDraftScope(connection) || r.SchemaVersion != 1 ||
		v == nil || !v.Valid(connection, r.ID) || r.Payload != (d.Payload{PlatformBailianChatDrafts: v}) {
		return nil, d.ErrUnavailable
	}
	return v, nil
}

func (s *PlatformChannels) bailianDraftView(ctx context.Context, c credential.ManagedConnection) *PlatformBailianDraftView {
	if c.Registration == nil || c.Registration.Template != providerpreset.PlatformBailianTextSetup {
		return nil
	}
	meta := (credential.Metadata{
		OrganizationID: c.OrganizationID, ConnectionID: c.ConnectionID, Provider: c.Provider,
		Channel: c.Channel, Account: c.Account, Region: c.Region, BaseURL: c.BaseURL,
		Revision: c.Revision, Enabled: c.Enabled, KeyPresent: c.KeyPresent,
	}).WithIdentity()
	if !registeredBailianDraftAccount(*c.Registration, meta, c.ConnectionID) {
		return nil
	}
	v := &PlatformBailianDraftView{Revision: d.NoRevision, Models: []d.PlatformBailianChatDraft{}}
	r, err := s.Reader.Current(ctx, d.PlatformBailianChatDraftScope(c.ConnectionID))
	if err == nil {
		var existing *d.PlatformBailianChatDrafts
		existing, err = bailianDraftsFromRevision(r, c.ConnectionID)
		if err == nil {
			v.Revision, v.Models = r.ID, existing.Models
		}
	}
	if err != nil && !errors.Is(err, d.ErrNotFound) {
		v.Unavailable = true
		return v
	}
	v.CanRegister = c.Enabled && c.KeyPresent && c.Revision > 0 && len(v.Models) < d.PlatformBailianChatDraftLimit &&
		s.Management != nil && s.Management.CanRegisterPreset(credential.PlatformOwner, providerpreset.PlatformBailianTextSetup)
	return v
}

// Reuses the original model publication authority, its connection lock and
// immutable receipt storage. The draft path can never resolve a credential.
func (s *PlatformChannels) registerBailianChatDraft(ctx context.Context, actor, key string, input PlatformPublishInput, authorize func(context.Context) bool) (d.Revision, error) {
	connection := input.Channel.ConnectionID
	if authorize == nil || !credential.IsRegisteredConnection(connection) || !d.ValidFact(actor, 128) ||
		!d.ValidFact(key, 128) || !d.ValidFact(input.ExpectedRevision, 128) ||
		input.ExpectedConnectionRevision < 1 || input.ExpectedConnectionRevision >= 1<<62 ||
		input.RegisteredText || input.ModelAction != "register" || input.CapabilityProfile != BailianPlainChatDraftProfile ||
		input.Channel.PriceID != "" || len(input.Channel.Organizations) != 0 || len(input.Channel.TextModels) != 0 ||
		input.TextModel == nil || !aicapability.ValidRegisteredPlainChatModel(input.TextModel.Model) ||
		input.TextModel.PriceID != "" || len(input.TextModel.Organizations) != 0 {
		return d.Revision{}, d.ErrInvalid
	}
	if s == nil || s.Catalog == nil || s.Catalog.Managed == nil || s.Management == nil || s.Writer == nil ||
		!s.Management.CanRegisterPreset(credential.PlatformOwner, providerpreset.PlatformBailianTextSetup) {
		return d.Revision{}, d.ErrNeedsConfiguration
	}
	identity, err := json.Marshal(struct {
		Actor string
		Input PlatformPublishInput
	}{actor, input})
	if err != nil {
		return d.Revision{}, d.ErrInvalid
	}
	digest := sha256.Sum256(identity)
	scope := d.PlatformBailianChatDraftScope(connection)
	check := func(ctx context.Context) error {
		if !authorize(ctx) {
			return ErrModelQueryForbidden
		}
		return nil
	}
	result, err := s.Writer.Publish(ctx, d.Command{Scope: scope, ActorID: actor, Key: key,
		AuthorizeWrite: check, Fingerprint: hex.EncodeToString(digest[:]),
		Input: d.Input{ExpectedRevision: input.ExpectedRevision},
	}, func(tx d.CredentialReader, revision string) (d.Payload, error) {
		store, ok := tx.(interface {
			d.CurrentReader
			LockPlatformSelection(context.Context, string) error
		})
		if !ok {
			return d.Payload{}, d.ErrUnavailable
		}
		if err := store.LockPlatformSelection(ctx, connection); err != nil {
			return d.Payload{}, err
		}
		if err := check(ctx); err != nil {
			return d.Payload{}, err
		}
		m := s.Catalog.Managed
		reg, err := m.Registrations.Registration(ctx, credential.PlatformOwner, connection)
		if err != nil {
			if errors.Is(err, credential.ErrNotFound) {
				return d.Payload{}, d.ErrNotFound
			}
			return d.Payload{}, d.ErrUnavailable
		}
		meta, err := m.Metadata.Metadata(ctx, credential.PlatformOwner, connection)
		if err != nil {
			return d.Payload{}, d.ErrUnavailable
		}
		if !registeredBailianDraftAccount(reg, meta, connection) || !meta.Enabled || !meta.KeyPresent ||
			meta.Revision != input.ExpectedConnectionRevision {
			return d.Payload{}, d.ErrConflict
		}
		out := &d.PlatformBailianChatDrafts{ConnectionID: connection}
		old, err := store.Current(ctx, scope)
		if err == nil {
			parsed, err := bailianDraftsFromRevision(old, connection)
			if err != nil {
				return d.Payload{}, err
			}
			out.Models = slices.Clone(parsed.Models)
		} else if !errors.Is(err, d.ErrNotFound) {
			return d.Payload{}, err
		}
		model := input.TextModel.Model
		if len(out.Models) >= d.PlatformBailianChatDraftLimit || slices.ContainsFunc(out.Models, func(m d.PlatformBailianChatDraft) bool { return m.Model == model }) {
			return d.Payload{}, d.ErrConflict
		}
		if s.DirectorySelection == nil || !s.DirectorySelection(reg.Template, connection, meta.Revision, model) {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
		out.Models = append(out.Models, d.PlatformBailianChatDraft{Model: model, Version: revision, CredentialRevision: meta.Revision})
		if !out.Valid(connection, revision) {
			return d.Payload{}, d.ErrUnavailable
		}
		return d.Payload{PlatformBailianChatDrafts: out}, nil
	})
	if err != nil {
		return d.Revision{}, err
	}
	if _, err := bailianDraftsFromRevision(result, connection); err != nil {
		return d.Revision{}, err
	}
	return result, nil
}

func (s *PlatformChannels) BailianChatDraftReceipt(ctx context.Context, connection, actor, key string) (d.Revision, error) {
	if !credential.IsRegisteredConnection(connection) || !d.ValidFact(actor, 128) || !d.ValidFact(key, 128) {
		return d.Revision{}, d.ErrInvalid
	}
	r, err := s.Writer.Receipt(ctx, d.PlatformBailianChatDraftScope(connection), key)
	if err != nil {
		return d.Revision{}, err
	}
	if r.ActorID != actor || r.Key != key {
		return d.Revision{}, d.ErrNotFound
	}
	if _, err := bailianDraftsFromRevision(r, connection); err != nil {
		return d.Revision{}, err
	}
	return r, nil
}
