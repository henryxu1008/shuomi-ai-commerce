package skillpersistence

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	"github.com/stretchr/testify/require"
)

func TestOrganizationCopyCannotReplacePersonalShareApproval(t *testing.T) {
	db, store := fixture(t)
	ctx := context.Background()
	p := d.Principal{UserID: "alice", OrganizationID: "org-a", UseOrganization: true}
	ref := createPersonal(t, store, p).Ref()
	service, err := d.NewService(store, func(context.Context) (d.Principal, error) { return p, nil })
	require.NoError(t, err)

	for _, configure := range []bool{false, true} {
		p.ConfigureOrganization = configure
		_, err := service.Execute(ctx, "organization", d.Command{Operation: "copy", Key: uuid.NewString(), Source: &ref})
		require.ErrorIs(t, err, d.ErrForbidden)
	}
	var count int64
	require.NoError(t, db.Raw("SELECT count(*) FROM skill_capability.skills WHERE owner_kind='ORGANIZATION'").Scan(&count).Error)
	require.Zero(t, count)
	require.NoError(t, db.Raw("SELECT count(*) FROM skill_capability.commands WHERE owner_kind='ORGANIZATION'").Scan(&count).Error)
	require.Zero(t, count)
	require.NoError(t, db.Raw("SELECT count(*) FROM skill_capability.share_requests").Scan(&count).Error)
	require.Zero(t, count)
}

func TestOrganizationCopyReplaysExistingPersonalCopyReceipt(t *testing.T) {
	db, store := fixture(t)
	ctx := context.Background()
	p := d.Principal{UserID: "alice", OrganizationID: "org-a", UseOrganization: true}
	ref := createPersonal(t, store, p).Ref()
	owner := d.Owner{Kind: d.OrganizationOwner, ID: p.OrganizationID}
	cmd := d.Command{Principal: p, Owner: owner, Operation: "copy", Key: uuid.NewString(), Source: &ref}
	// Seed a receipt for a copy committed before the approval check was enforced.
	prior := d.Receipt{ID: uuid.NewString(), Operation: "copy", Version: 1, Revision: 1, At: time.Now().UTC()}
	raw, err := json.Marshal(prior)
	require.NoError(t, err)
	require.NoError(t, db.Exec("INSERT INTO skill_capability.commands(owner_kind,owner_id,actor_id,key,fingerprint,receipt) VALUES(?,?,?,?,?,?)",
		owner.Kind, owner.ID, p.UserID, cmd.Key, commandFingerprint(cmd), raw).Error)

	service, err := d.NewService(store, func(context.Context) (d.Principal, error) { return p, nil })
	require.NoError(t, err)
	replay, err := service.Execute(ctx, "organization", cmd)
	require.NoError(t, err)
	require.Equal(t, prior, replay)
	cmd.AllowExport = true
	_, err = service.Execute(ctx, "organization", cmd)
	require.ErrorIs(t, err, d.ErrConflict)
}

func TestOfficialCopyStillCreatesPrivateDraft(t *testing.T) {
	_, store := fixture(t)
	ctx := context.Background()
	require.NoError(t, store.PrepareOfficial(ctx))
	p := d.Principal{UserID: "alice", OrganizationID: "org-a", UseOrganization: true}
	service, err := d.NewService(store, func(context.Context) (d.Principal, error) { return p, nil })
	require.NoError(t, err)
	source, _, err := service.Read(ctx, "official", d.OfficialReleaseID("official-method-v1:title-organize"), 1)
	require.NoError(t, err)
	ref := source.Ref()
	for _, target := range []string{"personal", "organization"} {
		cmd := d.Command{Operation: "copy", Key: uuid.NewString(), Source: &ref}
		receipt, err := service.Execute(ctx, target, cmd)
		require.NoError(t, err)
		draft, _, err := service.Read(ctx, target, receipt.ID, receipt.Version)
		require.NoError(t, err)
		require.Equal(t, d.Private, draft.Visibility)
		require.Equal(t, d.Draft, draft.State)
		require.Equal(t, &ref, draft.Source)
		require.Equal(t, source.Package, draft.Package)
	}
}
