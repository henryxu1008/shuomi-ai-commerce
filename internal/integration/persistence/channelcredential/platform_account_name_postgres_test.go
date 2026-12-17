package channelcredentialstore

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPlatformAccountNameAuthorizationAndOriginalReceipt(t *testing.T) {
	db, fixture := channelFixture(t)
	ctx := t.Context()
	require.NoError(t, InstallRegistrations(ctx, db))
	create := func(org, key string) credential.RegistrationResult {
		cmd, err := credential.NewRegistrationCommand(org, "fixture-seed", key, credential.RegistrationInput{
			Template: credential.OfficialMiniTemplate, Name: "原名称", APIKey: "synthetic-only",
		})
		require.NoError(t, err)
		result, err := fixture.CreateRegistration(ctx, cmd)
		require.NoError(t, err)
		return result
	}
	a, b, enterprise := create(credential.PlatformOwner, "a"), create(credential.PlatformOwner, "b"), create("enterprise", "enterprise")
	// Use the existing restricted title writer's registration and receipt grants.
	u, err := url.Parse(db.Dialector.(*postgres.Dialector).Config.DSN)
	require.NoError(t, err)
	u.User = url.UserPassword("fixture1089", "synthetic1089")
	root, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	rootPool, err := root.DB()
	require.NoError(t, err)
	defer rootPool.Close()
	require.NoError(t, root.Exec(`
 CREATE ROLE title_credential_writer LOGIN CONNECTION LIMIT 2 PASSWORD 'synthetic-name-writer' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
 GRANT CONNECT ON DATABASE channel1089 TO title_credential_writer;
 GRANT USAGE ON SCHEMA public TO title_credential_writer;
 GRANT SELECT,INSERT ON public.ai_channel_connections,public.ai_channel_connection_receipts,public.ai_channel_registrations TO title_credential_writer;
 GRANT UPDATE(revision,enabled,protection_key_id,secret_ciphertext) ON public.ai_channel_connections TO title_credential_writer;
 GRANT UPDATE(name,revision) ON public.ai_channel_registrations TO title_credential_writer;
 `).Error)
	u.User = url.UserPassword("title_credential_writer", "synthetic-name-writer")
	writer, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	writerPool, err := writer.DB()
	require.NoError(t, err)
	defer writerPool.Close()
	store, err := New(writer, fixture.protection)
	require.NoError(t, err)
	require.ErrorContains(t, writer.Exec("UPDATE public.ai_channel_registrations SET template='wrong' WHERE false").Error, "permission denied")
	binding := credential.PlatformAccountNameBinding{OwnerID: credential.PlatformOwner, MaintainerOrganizationID: "maintainer", ActorID: "operator", MemberID: "member", ConnectionID: a.Registration.ConnectionID, RequestKey: "original-name"}
	names := credential.RenameRegistrationInput{Name: "店铺运营账号", ExpectedRevision: 1}
	yes, no := func(context.Context) bool { return true }, func(context.Context) bool { return false }
	credSnapshot := func(id string) string {
		var snapshot string
		require.NoError(t, db.Raw("SELECT md5(row(c.*)::text) FROM public.ai_channel_connections c WHERE organization_id=? AND connection_id=?", credential.PlatformOwner, id).Row().Scan(&snapshot))
		return snapshot
	}
	initial := credSnapshot(binding.ConnectionID)
	assertName := func(id, name string, revision int64) {
		r, err := fixture.Registration(ctx, credential.PlatformOwner, id)
		require.NoError(t, err)
		require.Equal(t, name, r.Name)
		require.Equal(t, revision, r.Revision)
	}
	for allowedUntil := 0; allowedUntil < 3; allowedUntil++ {
		calls := 0
		_, err := store.RenamePlatformAccount(ctx, binding, names, func(context.Context) bool { calls++; return calls <= allowedUntil })
		require.ErrorIs(t, err, credential.ErrPlatformAccountWriteForbidden)
		require.Equal(t, allowedUntil+1, calls)
		assertName(binding.ConnectionID, "原名称", 1)
		_, err = store.PlatformAccountNameReceipt(ctx, binding, yes)
		require.ErrorIs(t, err, credential.ErrNotFound)
		require.Equal(t, initial, credSnapshot(binding.ConnectionID))
	}

	oldCommit := store.commitTransaction
	store.commitTransaction = func(tx *gorm.DB) error {
		require.NoError(t, tx.Commit().Error)
		return errors.New("synthetic ACK loss")
	}
	_, err = store.RenamePlatformAccount(ctx, binding, names, yes)
	require.ErrorIs(t, err, credential.ErrOutcomeUnknown)
	store.commitTransaction = oldCommit
	r, err := store.PlatformAccountNameReceipt(ctx, binding, yes)
	require.NoError(t, err)
	require.Equal(t, names.Name, r.Name)
	require.Equal(t, int64(2), r.Revision)
	require.Equal(t, initial, credSnapshot(binding.ConnectionID))
	repeat, err := store.RenamePlatformAccount(ctx, binding, names, yes)
	require.NoError(t, err)
	require.Equal(t, r, repeat)

	// While the receipt owner's command lock is held, the new operation must
	// not admit that actor or read back an existing receipt. Both POST replay
	// and GET hit the same locks before consulting the live fence.
	for _, attempt := range []func(func(context.Context) bool) error{
		func(auth func(context.Context) bool) error {
			_, err := store.RenamePlatformAccount(ctx, binding, names, auth)
			return err
		},
		func(auth func(context.Context) bool) error {
			_, err := store.PlatformAccountNameReceipt(ctx, binding, auth)
			return err
		},
	} {
		func() {
			hold := db.WithContext(ctx).Begin()
			require.NoError(t, hold.Error)
			defer hold.Rollback()
			require.NoError(t, hold.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "channel-command:"+binding.OwnerID+":"+binding.ActorID+":"+binding.RequestKey).Error)
			checked, done := make(chan struct{}, 1), make(chan error, 1)
			go func() { done <- attempt(func(context.Context) bool { checked <- struct{}{}; return false }) }()
			require.Eventually(t, func() bool {
				var count int
				e := root.Raw("SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a USING (pid) WHERE l.locktype='advisory' AND NOT l.granted AND a.usename='title_credential_writer'").Row().Scan(&count)
				return e == nil && count == 1
			}, 2*time.Second, 30*time.Millisecond)
			require.Empty(t, checked)
			require.NoError(t, hold.Rollback().Error)
			select {
			case e := <-done:
				require.ErrorIs(t, e, credential.ErrPlatformAccountWriteForbidden)
			case <-time.After(2 * time.Second):
				t.Fatal("readback did not release after advisory lock")
			}
			require.Len(t, checked, 1)
		}()
	}
	_, err = store.RenamePlatformAccount(ctx, binding, names, no)
	require.ErrorIs(t, err, credential.ErrPlatformAccountWriteForbidden)
	_, err = store.PlatformAccountNameReceipt(ctx, binding, no)
	require.ErrorIs(t, err, credential.ErrPlatformAccountWriteForbidden)
	readChecks := 0
	_, err = store.PlatformAccountNameReceipt(ctx, binding, func(context.Context) bool { readChecks++; return readChecks == 1 })
	require.ErrorIs(t, err, credential.ErrPlatformAccountWriteForbidden)
	for _, mutate := range []func(*credential.PlatformAccountNameBinding){
		func(b *credential.PlatformAccountNameBinding) { b.MaintainerOrganizationID = "different-maintainer" },
		func(b *credential.PlatformAccountNameBinding) { b.MemberID = "different-member" },
		func(b *credential.PlatformAccountNameBinding) { b.ActorID = "different-actor" },
		func(bn *credential.PlatformAccountNameBinding) { bn.ConnectionID = b.Registration.ConnectionID },
	} {
		other := binding
		mutate(&other)
		_, err = store.PlatformAccountNameReceipt(ctx, other, yes)
		require.ErrorIs(t, err, credential.ErrNotFound)
	}
	other := binding
	other.ConnectionID = enterprise.Registration.ConnectionID
	other.RequestKey = "wrong-enterprise-account"
	_, err = store.RenamePlatformAccount(ctx, other, names, yes)
	require.ErrorIs(t, err, credential.ErrNotFound)
	other = binding
	other.RequestKey = "stale-version"
	_, err = store.RenamePlatformAccount(ctx, other, names, yes)
	require.ErrorIs(t, err, credential.ErrConflict)
	_, err = store.RenamePlatformAccount(ctx, binding, credential.RenameRegistrationInput{Name: "替换原回执", ExpectedRevision: 2}, yes)
	require.ErrorIs(t, err, credential.ErrConflict)
	_, err = store.RenameReceipt(ctx, credential.PlatformOwner, binding.ActorID, binding.RequestKey)
	require.ErrorIs(t, err, credential.ErrUnavailable)

	other = binding
	other.ConnectionID = b.Registration.ConnectionID
	other.RequestKey = "disabled-name"
	disable := credential.Command{OrganizationID: credential.PlatformOwner, ActorID: "fixture-seed", Key: "disable-b", ConnectionID: b.Connection.ConnectionID,
		ExpectedRevision: 1, Provider: b.Connection.Provider, Channel: b.Connection.Channel, Region: b.Connection.Region,
		Account: b.Connection.Account, BaseURL: b.Connection.BaseURL, Enabled: false}
	off, err := fixture.Publish(ctx, disable)
	require.NoError(t, err)
	require.False(t, off.Enabled)
	disabled := credSnapshot(other.ConnectionID)
	_, err = store.RenamePlatformAccount(ctx, other, names, yes)
	require.NoError(t, err)
	assertName(other.ConnectionID, names.Name, 2)
	require.Equal(t, disabled, credSnapshot(other.ConnectionID))
}
