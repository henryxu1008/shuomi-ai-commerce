package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	c "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

type PlatformSettingsInput struct {
	d.PlatformSettingsEntry
	ExpectedRevision string `json:"expectedRevision"`
}
type PlatformSettingsView struct {
	d.PlatformSettingsEntry
	ConnectionID string `json:"connectionId"`
	Revision     string `json:"revision"`
}

// SettingsEpoch pins the row that an administrator actually selected; none
// of its fields establish eligibility. Compare with current owner facts.
type SettingsEpoch struct{ RegistrationRevision, CredentialRevision, Generation string }

func (x SettingsEpoch) Valid() bool {
	positive := func(s string) bool {
		n, err := strconv.ParseInt(s, 10, 64)
		return err == nil && n > 0 && strconv.FormatInt(n, 10) == s
	}
	return positive(x.RegistrationRevision) && positive(x.CredentialRevision) && d.ValidFact(x.Generation, 128)
}

func (s *PlatformChannels) settingsOrigin(ctx context.Context, reader d.CurrentReader, conn string, t d.SettingsTarget, expected *SettingsEpoch) (string, error) {
	if !c.IsRegisteredConnection(conn) || !t.Valid() {
		return "", d.ErrInvalid
	}
	if s == nil || s.Catalog == nil || s.Catalog.Managed == nil || s.Catalog.Managed.Registrations == nil || s.Catalog.Managed.Metadata == nil || reader == nil {
		return "", d.ErrUnavailable
	}
	owner := s.Catalog.Managed
	reg, e := owner.Registrations.Registration(ctx, c.PlatformOwner, conn)
	if e != nil {
		if errors.Is(e, c.ErrNotFound) {
			return "", d.ErrNotFound
		}
		return "", d.ErrUnavailable
	}
	meta, e := owner.Metadata.Metadata(ctx, c.PlatformOwner, conn)
	if e != nil {
		return "", d.ErrUnavailable
	}
	return settingsOriginWithFacts(ctx, reader, conn, t, reg, meta, expected)
}
func settingsOriginWithFacts(ctx context.Context, reader d.CurrentReader, conn string, t d.SettingsTarget, reg c.Registration, meta c.Metadata, expected *SettingsEpoch) (string, error) {
	if reg.OrganizationID != c.PlatformOwner || reg.ConnectionID != conn || reg.Revision < 1 || !reg.Matches(meta) || !meta.Enabled || !meta.KeyPresent || meta.Revision < 1 {
		return "", d.ErrConflict
	}
	origin := ""
	switch t.Source {
	case "bailian-draft":
		if !registeredBailianDraftAccount(reg, meta, conn) {
			return "", d.ErrNotFound
		}
		rev, e := reader.Current(ctx, d.PlatformBailianChatDraftScope(conn))
		if e != nil {
			return "", e
		}
		v, e := bailianDraftsFromRevision(rev, conn)
		if e != nil {
			return "", e
		}
		for _, r := range v.Models {
			if r.Model == t.Model {
				if r.CredentialRevision != meta.Revision {
					return "", d.ErrConflict
				}
				origin = r.Version
				break
			}
		}
	case "registered-text":
		if reg.Template != c.OfficialMiniTemplate && reg.Template != c.OpenAIResponsesTemplate {
			return "", d.ErrNotFound
		}
		rows, _, e := readPlatformChannelInScope(ctx, reader, conn, reg.Template == c.OfficialMiniTemplate)
		if e != nil {
			return "", e
		}
		for _, r := range rows.TextModels {
			if r.Model == t.Model {
				origin = r.Version
				break
			}
		}
	case "fixed-mini":
		if reg.Template != c.OfficialMiniTemplate || t.Model != miniModel {
			return "", d.ErrNotFound
		}
		origin = "fixed-mini-v1"
	default:
		return "", d.ErrInvalid
	}
	if origin == "" {
		return "", d.ErrNotFound
	}
	if expected != nil && *expected != (SettingsEpoch{RegistrationRevision: strconv.FormatInt(reg.Revision, 10), CredentialRevision: strconv.FormatInt(meta.Revision, 10), Generation: origin}) {
		return "", d.ErrConflict
	}
	versions, _ := json.Marshal([]string{reg.Template, strconv.FormatInt(reg.Revision, 10), strconv.FormatInt(meta.Revision, 10), t.Source, t.Model, origin})
	return aicapability.ScopedCommandID("ms-origin-", "management-only-settings-v1", c.PlatformOwner, conn, string(versions)), nil
}

func settingsRecord(r d.Revision, conn string) (*d.PlatformModelSettingsDrafts, error) {
	x := r.Payload.PlatformModelSettingsDrafts
	if r.SchemaVersion != 1 || r.Scope != d.PlatformSettingsDraftScope(conn) || !x.Valid(conn) || r.Payload != (d.Payload{PlatformModelSettingsDrafts: x}) {
		return nil, d.ErrUnavailable
	}
	return x, nil
}
func (s *PlatformChannels) SettingsDraft(ctx context.Context, op PlatformOpenAITextProbeOperator, conn string, t d.SettingsTarget, expected SettingsEpoch, authorize func(context.Context) bool) (PlatformSettingsView, error) {
	var v PlatformSettingsView
	if !s.openAIProbeActor(op, authorize, ctx) {
		return v, ErrModelQueryForbidden
	}
	if !expected.Valid() {
		return v, d.ErrInvalid
	}
	origin, e := s.settingsOrigin(ctx, s.Reader, conn, t, &expected)
	if e != nil {
		return v, e
	}
	v = PlatformSettingsView{PlatformSettingsEntry: d.PlatformSettingsEntry{SettingsTarget: t, OriginVersion: origin}, ConnectionID: conn, Revision: d.NoRevision}
	r, e := s.Reader.Current(ctx, d.PlatformSettingsDraftScope(conn))
	if e == nil {
		x, e := settingsRecord(r, conn)
		if e != nil {
			return PlatformSettingsView{}, e
		}
		v.Revision = r.ID
		for _, item := range x.Entries {
			if item.SettingsTarget == t && item.OriginVersion == origin {
				v.PlatformSettingsEntry = item
				break
			}
		}
	} else if !errors.Is(e, d.ErrNotFound) {
		return PlatformSettingsView{}, e
	}
	// Recheck after the draft read. A concurrent rotation or re-registration
	// must not expose the previous generation on the new row.
	if _, e := s.settingsOrigin(ctx, s.Reader, conn, t, &expected); e != nil {
		return PlatformSettingsView{}, e
	}
	if !s.openAIProbeActor(op, authorize, ctx) {
		return PlatformSettingsView{}, ErrModelQueryForbidden
	}
	return v, nil
}
func (s *PlatformChannels) SaveSettingsDraft(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, key string, in PlatformSettingsInput, authorize func(context.Context) bool) (PlatformSettingsView, error) {
	var z PlatformSettingsView
	live := func(ctx context.Context) error {
		if !s.openAIProbeActor(op, authorize, ctx) {
			return ErrModelQueryForbidden
		}
		return nil
	}
	if e := live(ctx); e != nil {
		return z, e
	}
	if s.Writer == nil || s.Reader == nil {
		return z, d.ErrUnavailable
	}
	if !c.IsRegisteredConnection(conn) || !in.SettingsTarget.Valid() || !in.Settings.Valid() || !aicapability.IsScopedCommandID("ms-origin-", in.OriginVersion) || !d.ValidFact(in.ExpectedRevision, 128) || !aicapability.ValidOpenAIFixedMiniRequestKey(key) {
		return z, d.ErrInvalid
	}
	data, e := json.Marshal(struct {
		Op    PlatformOpenAITextProbeOperator
		Conn  string
		Input PlatformSettingsInput
	}{op, conn, in})
	if e != nil {
		return z, d.ErrInvalid
	}
	hash := sha256.Sum256(data)
	scope := d.PlatformSettingsDraftScope(conn)
	r, e := s.Writer.Publish(ctx, d.Command{Scope: scope, ActorID: op.Actor, Key: key, Fingerprint: hex.EncodeToString(hash[:]), AuthorizeWrite: live, Input: d.Input{ExpectedRevision: in.ExpectedRevision}}, func(tx d.CredentialReader, _ string) (d.Payload, error) {
		var zero d.Payload
		tr, ok := tx.(interface {
			d.CurrentReader
			LockPlatformSettingsOrigin(context.Context, string) (c.Registration, c.Metadata, error)
		})
		if !ok {
			return zero, d.ErrUnavailable
		}
		reg, meta, e := tr.LockPlatformSettingsOrigin(ctx, conn)
		if e != nil {
			return zero, e
		}
		if e := live(ctx); e != nil {
			return zero, e
		}
		origin, e := settingsOriginWithFacts(ctx, tr, conn, in.SettingsTarget, reg, meta, nil)
		if e != nil {
			return zero, e
		}
		if in.OriginVersion != origin {
			return zero, d.ErrConflict
		}
		next := &d.PlatformModelSettingsDrafts{ConnectionID: conn, MemberID: op.Member, OrganizationID: op.Organization, ProjectID: op.Project, Changed: in.PlatformSettingsEntry}
		previous, e := tr.Current(ctx, scope)
		if e == nil {
			x, e := settingsRecord(previous, conn)
			if e != nil {
				return zero, e
			}
			next.Entries = slices.DeleteFunc(slices.Clone(x.Entries), func(v d.PlatformSettingsEntry) bool { return v.SettingsTarget == in.SettingsTarget })
		} else if !errors.Is(e, d.ErrNotFound) {
			return zero, e
		}
		if in.Settings != (d.PlatformModelSettings{}) {
			// Bound the stored collection even after many removed/re-added registrations.
			if len(next.Entries) >= 128 {
				filtered := next.Entries[:0]
				for _, r := range next.Entries {
					token, e := settingsOriginWithFacts(ctx, tr, conn, r.SettingsTarget, reg, meta, nil)
					if e != nil && !errors.Is(e, d.ErrNotFound) && !errors.Is(e, d.ErrConflict) {
						return zero, e
					}
					if e == nil && token == r.OriginVersion {
						filtered = append(filtered, r)
					}
				}
				next.Entries = filtered
			}
			if len(next.Entries) >= 128 {
				return zero, d.ErrConflict
			}
			next.Entries = append(next.Entries, in.PlatformSettingsEntry)
		}
		if !next.Valid(conn) {
			return zero, d.ErrInvalid
		}
		return d.Payload{PlatformModelSettingsDrafts: next}, nil
	})
	if e != nil {
		return z, e
	}
	view, e := s.settingsReceipt(ctx, op, conn, key, r, authorize)
	if e != nil {
		return z, d.ErrOutcomeUnknown
	} // already committed: do not discard the recovery key.
	return view, nil
}
func (s *PlatformChannels) settingsReceipt(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, key string, r d.Revision, authorize func(context.Context) bool) (PlatformSettingsView, error) {
	var z PlatformSettingsView
	if !s.openAIProbeActor(op, authorize, ctx) {
		return z, ErrModelQueryForbidden
	}
	x, e := settingsRecord(r, conn)
	if e != nil {
		return z, e
	}
	if r.ActorID != op.Actor || r.Key != key || x.MemberID != op.Member || x.ProjectID != op.Project || x.OrganizationID != op.Organization {
		return z, d.ErrNotFound
	}
	return PlatformSettingsView{PlatformSettingsEntry: x.Changed, ConnectionID: conn, Revision: r.ID}, nil
}
func (s *PlatformChannels) SettingsDraftReceipt(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, key string, authorize func(context.Context) bool) (PlatformSettingsView, error) {
	var z PlatformSettingsView
	if !s.openAIProbeActor(op, authorize, ctx) {
		return z, ErrModelQueryForbidden
	}
	if !c.IsRegisteredConnection(conn) || !aicapability.ValidOpenAIFixedMiniRequestKey(key) {
		return z, d.ErrInvalid
	}
	if s.Writer == nil {
		return z, d.ErrUnavailable
	}
	r, e := s.Writer.Receipt(ctx, d.PlatformSettingsDraftScope(conn), key)
	if e != nil {
		return z, e
	}
	return s.settingsReceipt(ctx, op, conn, key, r, authorize)
}
