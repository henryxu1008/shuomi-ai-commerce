package routeconfiguration

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type linkedSettingsStore struct {
	testLinkRepository
	heads      map[d.Scope]d.Revision
	account    *scopedDirectoryAccount
	receiptErr error
}

func (s *linkedSettingsStore) Receipt(ctx context.Context, scope d.Scope, key string) (d.Revision, error) {
	if s.receiptErr != nil {
		return d.Revision{}, s.receiptErr
	}
	return s.testLinkRepository.Receipt(ctx, scope, key)
}

func (s *linkedSettingsStore) LockPlatformSettingsOrigin(_ context.Context, conn string) (cred.Registration, cred.Metadata, error) {
	if conn != s.account.reg.ConnectionID {
		return cred.Registration{}, cred.Metadata{}, d.ErrConflict
	}
	return s.account.reg, s.account.meta, nil
}

func (s *linkedSettingsStore) Publish(ctx context.Context, cmd d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	old := s.heads[cmd.Scope].ID
	if old == "" {
		old = d.NoRevision
	}
	if old != cmd.Input.ExpectedRevision {
		return d.Revision{}, d.ErrConflict
	}
	id := uuid.NewString()
	payload, err := build(s, id)
	if err != nil {
		return d.Revision{}, err
	}
	r := d.Revision{ID: id, SchemaVersion: 1, Scope: cmd.Scope, ActorID: cmd.ActorID, Key: cmd.Key, Payload: payload}
	s.heads[cmd.Scope] = r
	return r, nil
}

func TestFirstPriceLinkPreservesOnlyMatchingSettingsDraft(t *testing.T) {
	ctx := t.Context()
	op := PlatformOpenAITextProbeOperator{"ops", "project", "operator", "member"}
	conn := ai.ScopedCommandID("uc-", "fixture", cred.PlatformOwner, op.Actor, "one")
	account := &scopedDirectoryAccount{
		reg:  cred.Registration{OrganizationID: cred.PlatformOwner, ConnectionID: conn, Template: cred.OfficialMiniTemplate, Name: "fixture", Revision: 1},
		meta: cred.Metadata{OrganizationID: cred.PlatformOwner, ConnectionID: conn, Provider: "openai", Region: "global", Account: "default", Channel: cred.OfficialOpenAIChannel, BaseURL: cred.OfficialOpenAIBaseURL, Revision: 1, Enabled: true, KeyPresent: true}.WithIdentity(),
	}
	accounts := scopedDirectoryStore{cred.PlatformOwner: account}
	target := d.SettingsTarget{Source: "registered-text", Model: "future-text"}
	price := ai.ScopedCommandID("text-", "auto-price-v1", conn, op.Actor, target.Model)
	before, after := d.PlatformChannel{ConnectionID: conn}, d.PlatformChannel{ConnectionID: conn}
	require.NoError(t, before.SetTextModel(d.PlatformTextModelInput{Model: target.Model}, "original"))
	require.NoError(t, after.SetTextModel(d.PlatformTextModelInput{Model: target.Model, PriceID: price}, "linked"))
	scope, key := d.PlatformRegisteredTextScope(conn), "auto-rate-"+uuid.NewString()
	book := &d.PlatformPricesSnapshot{Automatic: []d.AutomaticTextPrice{{ConnectionID: conn, Model: target.Model, ModelVersion: "linked", PriceID: price, CredentialRevision: 1}}}
	repo := &linkedSettingsStore{account: account, heads: map[d.Scope]d.Revision{}}
	repo.Repository = &bailianVerificationFixture{heads: repo.heads}
	repo.parent = d.Revision{ID: "original", SchemaVersion: 1, Scope: scope, Payload: d.Payload{PlatformChannel: &before, PlatformRegisteredTextCredentialRevision: 1}}
	repo.child = d.Revision{ID: "linked", SchemaVersion: 1, Parent: repo.parent.ID, Scope: scope, Key: key, ActorID: op.Actor, Fingerprint: "paired", Payload: d.Payload{PlatformChannel: &after, PlatformRegisteredTextCredentialRevision: 1}}
	repo.prices = d.Revision{Scope: d.PlatformPricesScope(), Key: key, ActorID: op.Actor, Fingerprint: "paired", Payload: d.Payload{PlatformPrices: book}}
	repo.heads[scope] = repo.parent
	s := &PlatformChannels{ProjectID: op.Project, MaintainerOrganization: op.Organization, Reader: repo, Writer: repo, Catalog: &SharedCatalog{Managed: &ManagedDefinitions{Metadata: accounts, Registrations: accounts}}, TextTests: &TextTests{cfg: TextTestConfig{Operator: op}}}
	allow := func(context.Context) bool { return true }
	read := func(epoch SettingsEpoch) PlatformSettingsView {
		t.Helper()
		v, err := s.SettingsDraft(ctx, op, conn, target, epoch, allow)
		require.NoError(t, err)
		return v
	}
	save := func(v PlatformSettingsView) (PlatformSettingsView, error) {
		return s.SaveSettingsDraft(ctx, op, conn, uuid.NewString(), PlatformSettingsInput{PlatformSettingsEntry: v.PlatformSettingsEntry, ExpectedRevision: v.Revision}, allow)
	}
	old, current := SettingsEpoch{"1", "1", "original"}, SettingsEpoch{"1", "1", "linked"}
	draft := read(old)
	draft.Settings = d.PlatformModelSettings{Tools: "deny", Vision: "allow"}
	saved, err := save(draft)
	require.NoError(t, err)
	repo.heads[scope] = repo.child
	fresh := read(current)
	require.Equal(t, saved.Settings, fresh.Settings)
	require.Equal(t, saved.Revision, fresh.Revision)
	require.NotEqual(t, saved.OriginVersion, fresh.OriginVersion)
	_, err = s.SettingsDraft(ctx, op, conn, target, old, allow)
	require.ErrorIs(t, err, d.ErrConflict)
	_, err = save(saved)
	require.ErrorIs(t, err, d.ErrConflict)
	repo.prices.Fingerprint = "different"
	require.Empty(t, read(current).Settings)
	repo.prices.Fingerprint = "paired"
	account.reg.Revision++
	require.Empty(t, read(SettingsEpoch{"2", "1", "linked"}).Settings)
	account.reg.Revision--
	account.meta.Revision++
	account.meta = account.meta.WithIdentity()
	require.Empty(t, read(SettingsEpoch{"1", "2", "linked"}).Settings)
	account.meta.Revision--
	account.meta = account.meta.WithIdentity()

	// Saving another row at capacity must only prune truly obsolete drafts.
	rows := repo.heads[d.PlatformSettingsDraftScope(conn)].Payload.PlatformModelSettingsDrafts
	require.Equal(t, saved.PlatformSettingsEntry, rows.Entries[0])
	for i := 1; i < 128; i++ {
		removed := saved.PlatformSettingsEntry
		removed.Model = fmt.Sprintf("removed-%d", i)
		rows.Entries = append(rows.Entries, removed)
	}
	mini, err := s.SettingsDraft(ctx, op, conn, d.SettingsTarget{Source: "fixed-mini", Model: miniModel}, SettingsEpoch{"1", "1", "fixed-mini-v1"}, allow)
	require.NoError(t, err)
	mini.Settings.Tools = "allow"
	repo.receiptErr = d.ErrUnavailable
	_, err = save(mini)
	require.ErrorIs(t, err, d.ErrUnavailable)
	require.Equal(t, saved.Revision, repo.heads[d.PlatformSettingsDraftScope(conn)].ID)
	repo.receiptErr = nil
	_, err = save(mini)
	require.NoError(t, err)
	require.Equal(t, saved.Settings, read(current).Settings)
	_, err = save(fresh)
	require.ErrorIs(t, err, d.ErrConflict)
	fresh = read(current)
	fresh.Settings.Tools = "allow"
	updated, err := save(fresh)
	require.NoError(t, err)
	require.Equal(t, fresh.OriginVersion, updated.OriginVersion)
	require.Equal(t, updated, read(current))
	updated.Settings = d.PlatformModelSettings{}
	_, err = save(updated)
	require.NoError(t, err)
	require.Empty(t, read(current).Settings)
}
