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

type EnterpriseBailianDraftView struct {
	Revision    string                          `json:"revision"`
	Models      []d.EnterpriseBailianModelDraft `json:"models"`
	CanRegister bool                            `json:"canRegister"`
	Unavailable bool                            `json:"unavailable,omitempty"`
}

type EnterpriseBailianDraftInput struct {
	ExpectedRevision           string `json:"expectedRevision"`
	ExpectedCredentialRevision int64  `json:"expectedCredentialRevision,string"`
	Model                      string `json:"model"`
}

func enterpriseBailianDraftsFromRevision(r d.Revision, scope d.Scope, connection string) (*d.EnterpriseBailianModelDrafts, error) {
	v := r.Payload.EnterpriseBailianCatalogDrafts
	// The draft representation is identical to the established catalog format.
	// The persisted enterprise namespace and owner are disjoint from both
	// platform publication and the active ordinary-chat configuration.
	if r.Scope != scope || r.SchemaVersion != 1 || v == nil || !credential.ValidID(v.LastMemberID) || !v.Drafts.Valid(connection, r.ID) ||
		r.Payload != (d.Payload{EnterpriseBailianCatalogDrafts: v}) {
		return nil, d.ErrUnavailable
	}
	return &v.Drafts, nil
}

func ReadEnterpriseBailianDrafts(ctx context.Context, db d.CurrentReader, c credential.ManagedConnection, writeAllowed bool) *EnterpriseBailianDraftView {
	if c.OrganizationID == credential.PlatformOwner || !credential.ValidID(c.OrganizationID) || !credential.IsRegisteredConnection(c.ConnectionID) ||
		c.Registration == nil || c.Registration.Template != credential.EnterpriseBailianCatalog {
		return nil
	}
	v := &EnterpriseBailianDraftView{Revision: d.NoRevision, Models: []d.EnterpriseBailianModelDraft{}}
	if db == nil {
		v.Unavailable = true
		return v
	}
	scope := d.EnterpriseBailianCatalogDraftScope(c.OrganizationID, c.ConnectionID)
	r, err := db.Current(ctx, scope)
	if err == nil {
		var saved *d.EnterpriseBailianModelDrafts
		saved, err = enterpriseBailianDraftsFromRevision(r, scope, c.ConnectionID)
		if err == nil {
			v.Revision, v.Models = r.ID, saved.Models
		}
	}
	if err != nil && !errors.Is(err, d.ErrNotFound) {
		v.Unavailable = true
		return v
	}
	v.CanRegister = writeAllowed && c.Enabled && c.KeyPresent && c.Revision > 0 && len(v.Models) < d.EnterpriseBailianModelDraftLimit
	return v
}

func WriteEnterpriseBailianDraft(ctx context.Context, db d.Repository, org, actor, member, connection, key string, in EnterpriseBailianDraftInput, authorize func(context.Context) error, selected func() bool) (d.EnterpriseBailianModelDraft, error) {
	return writeTextDraft(ctx, db, org, actor, member, connection, key, in, authorize, selected, "")
}
func writeTextDraft(ctx context.Context, db d.Repository, org, actor, member, connection, key string, in EnterpriseBailianDraftInput, authorize func(context.Context) error, selected func() bool, template string) (d.EnterpriseBailianModelDraft, error) {
	var zero d.EnterpriseBailianModelDraft
	scope := d.OwnedTextDraftScope(org, connection, template)
	if template == "" {
		scope = d.EnterpriseBailianCatalogDraftScope(org, connection)
	}
	if ctx == nil || db == nil || !scope.Valid() || org == credential.PlatformOwner || !credential.IsRegisteredConnection(connection) ||
		!credential.ValidID(actor) || !credential.ValidID(member) || !credential.ValidID(key) || !d.ValidFact(in.ExpectedRevision, 128) ||
		in.ExpectedCredentialRevision <= 0 || in.ExpectedCredentialRevision >= 1<<62 || !credential.ValidEnterpriseBailianModel(in.Model) || authorize == nil {
		return zero, d.ErrInvalid
	}
	if err := authorize(ctx); err != nil {
		return zero, err
	}
	h, err := json.Marshal(struct {
		Actor, Member string
		Input         EnterpriseBailianDraftInput
	}{actor, member, in})
	if err != nil {
		return zero, d.ErrInvalid
	}
	digest := sha256.Sum256(h)
	r, err := db.Publish(ctx, d.Command{
		Scope: scope, ActorID: actor, Key: key, Fingerprint: hex.EncodeToString(digest[:]), AuthorizeWrite: authorize,
		Input: d.Input{ExpectedRevision: in.ExpectedRevision},
	}, func(tx d.CredentialReader, revision string) (d.Payload, error) {
		store, ok := tx.(d.CurrentReader)
		if !ok {
			return d.Payload{}, d.ErrUnavailable
		}
		var reg credential.Registration
		var meta credential.Metadata
		var err error
		if template == "" {
			locker, ok := tx.(interface {
				LockEnterpriseBailianDraftCredential(context.Context, string, string) (credential.Registration, credential.Metadata, error)
			})
			if !ok {
				return d.Payload{}, d.ErrUnavailable
			}
			reg, meta, err = locker.LockEnterpriseBailianDraftCredential(ctx, org, connection)
		} else {
			locker, ok := tx.(interface {
				LockRegisteredChatCredential(context.Context, string, string) (credential.Registration, credential.Metadata, error)
			})
			if !ok {
				return d.Payload{}, d.ErrUnavailable
			}
			reg, meta, err = locker.LockRegisteredChatCredential(ctx, org, connection)
		}
		if err != nil {
			return d.Payload{}, err
		}
		if err := authorize(ctx); err != nil {
			return d.Payload{}, err
		}
		if meta.OrganizationID != org || meta.ConnectionID != connection || meta.Revision != in.ExpectedCredentialRevision ||
			template == "" && !meta.EnterpriseBailianCatalogAccount() || template != "" && (reg.Template != template || !meta.OwnedTextAccount() && !meta.OwnedGRSaiImageAccount()) || !reg.Matches(meta) {
			return d.Payload{}, d.ErrConflict
		}
		out := &d.EnterpriseBailianModelDrafts{ConnectionID: connection}
		old, err := store.Current(ctx, scope)
		if err == nil {
			v, err := enterpriseBailianDraftsFromRevision(old, scope, connection)
			if err != nil {
				return d.Payload{}, err
			}
			out.Models = append(out.Models, v.Models...)
		} else if !errors.Is(err, d.ErrNotFound) {
			return d.Payload{}, err
		}
		for _, m := range out.Models {
			if m.Model == in.Model {
				return d.Payload{}, d.ErrConflict
			}
		}
		if selected == nil || !selected() {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
		out.Models = append(out.Models, d.EnterpriseBailianModelDraft{Model: in.Model, Version: revision, CredentialRevision: meta.Revision})
		if !out.Valid(connection, revision) {
			return d.Payload{}, d.ErrInvalid
		}
		return d.Payload{EnterpriseBailianCatalogDrafts: &d.EnterpriseBailianCatalogDraftRecord{Drafts: *out, LastMemberID: member}}, nil
	})
	if err != nil {
		return zero, err
	}
	if err := authorize(ctx); err != nil {
		return zero, err
	}
	return enterpriseBailianDraftReceipt(r, scope, actor, member, connection, key)
}

func ReadEnterpriseBailianDraftReceipt(ctx context.Context, db d.Repository, org, actor, member, connection, key string) (d.EnterpriseBailianModelDraft, error) {
	scope := d.EnterpriseBailianCatalogDraftScope(org, connection)
	if db == nil || !scope.Valid() || org == credential.PlatformOwner || !credential.IsRegisteredConnection(connection) || !credential.ValidID(actor) || !credential.ValidID(key) {
		return d.EnterpriseBailianModelDraft{}, d.ErrInvalid
	}
	r, err := db.Receipt(ctx, scope, key)
	if err != nil {
		return d.EnterpriseBailianModelDraft{}, err
	}
	return enterpriseBailianDraftReceipt(r, scope, actor, member, connection, key)
}
func enterpriseBailianDraftReceipt(r d.Revision, scope d.Scope, actor, member, connection, key string) (d.EnterpriseBailianModelDraft, error) {
	if r.ActorID != actor || r.Key != key {
		return d.EnterpriseBailianModelDraft{}, d.ErrNotFound
	}
	v, err := enterpriseBailianDraftsFromRevision(r, scope, connection)
	if err != nil {
		return d.EnterpriseBailianModelDraft{}, err
	}
	if r.Payload.EnterpriseBailianCatalogDrafts.LastMemberID != member {
		return d.EnterpriseBailianModelDraft{}, d.ErrNotFound
	}
	return v.Models[len(v.Models)-1], nil
}
