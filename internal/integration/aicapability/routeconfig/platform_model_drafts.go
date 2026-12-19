package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

const OfficialOpenAIModelDraftProfile = "official-openai-model-draft-v1"

type PlatformModelDraftView struct {
	Revision       string                `json:"revision,omitempty"`
	Unavailable    bool                  `json:"unavailable,omitempty"`
	AvailableModel string                `json:"availableModel,omitempty"`
	Saved          *d.PlatformModelDraft `json:"saved,omitempty"`
}

func officialOpenAIDraftChannel(reg credential.Registration, meta credential.Metadata, connection string) bool {
	return reg.OrganizationID == credential.PlatformOwner && reg.ConnectionID == connection &&
		reg.Template == credential.OfficialMiniTemplate && reg.Matches(meta)
}

func modelDraftFromRevision(r d.Revision, connection string) (*d.PlatformModelDraft, error) {
	if r.Scope != d.PlatformModelDraftScope(connection) || r.SchemaVersion != 1 ||
		r.Payload.PlatformModelDraft == nil || !r.Payload.PlatformModelDraft.Valid(connection, r.ID) ||
		r.Payload != (d.Payload{PlatformModelDraft: r.Payload.PlatformModelDraft}) {
		return nil, d.ErrUnavailable
	}
	return r.Payload.PlatformModelDraft, nil
}

// Completing a saved, server-defined draft does not select a new model.
// Check its original scope in the publishing transaction, never the client view.
func (s *PlatformChannels) savedOfficialDraftMatches(ctx context.Context, tx d.CurrentReader, connection, model string) bool {
	if connection != s.OfficialOpenAIModelDraftConnection || model != credential.OpenAIResponsesModel {
		return false
	}
	r, err := tx.Current(ctx, d.PlatformModelDraftScope(connection))
	if err != nil {
		return false
	}
	draft, err := modelDraftFromRevision(r, connection)
	return err == nil && draft.Model == model
}

func (s *PlatformChannels) modelDraftView(ctx context.Context, c credential.ManagedConnection) (*PlatformModelDraftView, error) {
	if s.OfficialOpenAIModelDraftConnection != c.ConnectionID || c.Registration == nil || c.Registration.Template != credential.OfficialMiniTemplate {
		return nil, nil
	}
	meta := (credential.Metadata{
		OrganizationID: c.OrganizationID, ConnectionID: c.ConnectionID,
		Provider: c.Provider, Channel: c.Channel, Account: c.Account, Region: c.Region,
		BaseURL: c.BaseURL, Revision: c.Revision, Enabled: c.Enabled, KeyPresent: c.KeyPresent,
	}).WithIdentity()
	if !officialOpenAIDraftChannel(*c.Registration, meta, c.ConnectionID) {
		return nil, nil
	}
	saved, err := s.currentModelDraft(ctx, c.ConnectionID)
	if errors.Is(err, d.ErrNotFound) {
		if s.OfficialOpenAIModelDraftConnection != c.ConnectionID || !c.Enabled || !c.KeyPresent || c.Revision < 1 {
			return nil, nil
		}
		return &PlatformModelDraftView{Revision: d.NoRevision, AvailableModel: credential.OpenAIResponsesModel}, nil
	}
	if err != nil {
		return nil, err
	}
	return &PlatformModelDraftView{Revision: saved.Version, Saved: saved}, nil
}

func (s *PlatformChannels) currentModelDraft(ctx context.Context, connection string) (*d.PlatformModelDraft, error) {
	r, err := s.Reader.Current(ctx, d.PlatformModelDraftScope(connection))
	if err != nil {
		return nil, err
	}
	return modelDraftFromRevision(r, connection)
}

// There is no secret reader, outbound transport or qualifier on this path.
func (s *PlatformChannels) registerOfficialOpenAIModelDraft(ctx context.Context, actor, key string, input PlatformPublishInput, authorize func(context.Context) bool) (d.Revision, error) {
	connection := input.Channel.ConnectionID
	if !credential.IsRegisteredConnection(connection) || !d.ValidFact(actor, 128) || !d.ValidFact(key, 128) ||
		!d.ValidFact(input.ExpectedRevision, 128) || input.ExpectedConnectionRevision < 1 || input.ExpectedConnectionRevision >= 1<<62 ||
		input.Channel.PriceID != "" || len(input.Channel.Organizations) != 0 || len(input.Channel.TextModels) != 0 ||
		input.ModelAction != "register" || input.CapabilityProfile != OfficialOpenAIModelDraftProfile ||
		input.TextModel == nil || input.TextModel.Model != credential.OpenAIResponsesModel ||
		input.TextModel.PriceID != "" || len(input.TextModel.Organizations) != 0 {
		return d.Revision{}, d.ErrInvalid
	}
	if s.OfficialOpenAIModelDraftConnection != connection || s.Catalog == nil || s.Catalog.Managed == nil {
		return d.Revision{}, d.ErrNeedsConfiguration
	}
	if _, err := s.currentModelDraft(ctx, connection); err != nil && !errors.Is(err, d.ErrNotFound) {
		return d.Revision{}, d.ErrUnavailable
	}
	identity, err := json.Marshal(struct {
		Actor string
		Input PlatformPublishInput
	}{actor, input})
	if err != nil {
		return d.Revision{}, d.ErrInvalid
	}
	// The existing writer serializes same-key attempts before checking receipts.
	// A different key cannot create another draft for this connection and model.
	digest := sha256.Sum256(identity)
	scope := d.PlatformModelDraftScope(connection)
	check := func(ctx context.Context) error {
		if !authorize(ctx) {
			return ErrModelQueryForbidden
		}
		return nil
	}
	r, err := s.Writer.Publish(ctx, d.Command{
		Scope: scope, ActorID: actor, Key: key, AuthorizeWrite: check, Fingerprint: hex.EncodeToString(digest[:]),
		Input: d.Input{ExpectedRevision: input.ExpectedRevision},
	}, func(tx d.CredentialReader, version string) (d.Payload, error) {
		store, ok := tx.(interface {
			d.CurrentReader
			LockPlatformSelection(context.Context, string) error
		})
		if !ok {
			return d.Payload{}, d.ErrUnavailable
		}
		// Same lock used by model publication and credential rotation. No
		// request is sent and it is not a lock on a credential secret reader.
		if err := store.LockPlatformSelection(ctx, connection); err != nil {
			return d.Payload{}, err
		}
		if err := check(ctx); err != nil {
			return d.Payload{}, err
		}
		reg, err := s.Catalog.Managed.Registrations.Registration(ctx, credential.PlatformOwner, connection)
		if err != nil {
			if errors.Is(err, credential.ErrNotFound) {
				return d.Payload{}, d.ErrNotFound
			}
			return d.Payload{}, d.ErrUnavailable
		}
		meta, err := s.Catalog.Managed.Metadata.Metadata(ctx, credential.PlatformOwner, connection)
		if err != nil {
			return d.Payload{}, d.ErrUnavailable
		}
		if !officialOpenAIDraftChannel(reg, meta, connection) || !meta.Enabled || !meta.KeyPresent ||
			meta.Revision != input.ExpectedConnectionRevision {
			return d.Payload{}, d.ErrConflict
		}
		_, err = store.Current(ctx, scope)
		if !errors.Is(err, d.ErrNotFound) {
			if err != nil {
				return d.Payload{}, err
			}
			return d.Payload{}, d.ErrConflict
		}
		return d.Payload{PlatformModelDraft: &d.PlatformModelDraft{ConnectionID: connection, Model: credential.OpenAIResponsesModel, Version: version}}, nil
	})
	if err != nil {
		return d.Revision{}, err
	}
	if _, err := modelDraftFromRevision(r, connection); err != nil {
		return d.Revision{}, err
	}
	return r, nil
}

func (s *PlatformChannels) ModelDraftReceipt(ctx context.Context, connection, actor, key string) (d.Revision, error) {
	if !credential.IsRegisteredConnection(connection) || !d.ValidFact(actor, 128) || !d.ValidFact(key, 128) {
		return d.Revision{}, d.ErrInvalid
	}
	r, err := s.Writer.Receipt(ctx, d.PlatformModelDraftScope(connection), key)
	if err != nil {
		return d.Revision{}, err
	}
	if r.ActorID != actor || r.Key != key {
		return d.Revision{}, d.ErrNotFound
	}
	if _, err := modelDraftFromRevision(r, connection); err != nil {
		return d.Revision{}, err
	}
	return r, nil
}
