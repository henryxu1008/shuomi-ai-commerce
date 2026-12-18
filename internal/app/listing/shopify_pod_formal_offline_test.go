//go:build podformaloffline

package listingapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	effectsstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	admin "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type podFormalFakeFixture struct {
	mode                            string
	image                           string
	size                            int64
	ticketN, bytesN, createN, readN atomic.Int32
	observePhase                    func(string)
	afterRead                       func()
}

func (f *podFormalFakeFixture) ticket(_ context.Context, _ admin.PODOpaqueID, fresh func() error) error {
	if err := fresh(); err != nil {
		return err
	}
	f.observePhase("ticket")
	f.ticketN.Add(1)
	if f.mode == "lost_ticket" {
		return errPODFormalHold
	}
	return nil
}
func (f *podFormalFakeFixture) bytes(_ context.Context, png []byte) error {
	f.observePhase("bytes")
	f.bytesN.Add(1)
	if f.mode == "lost_bytes" || fmt.Sprintf("%x", sha256.Sum256(png)) != f.image {
		return errPODFormalHold
	}
	return nil
}
func (f *podFormalFakeFixture) create(_ context.Context) (string, error) {
	f.observePhase("create")
	f.createN.Add(1)
	if f.mode == "lost_ack" {
		return "", errPODFormalHold
	}
	if f.mode == "invalid_ack" {
		return "malformed", nil
	}
	return "gid://shopify/Product/15", nil
}
func (f *podFormalFakeFixture) read(_ context.Context, key admin.PODOpaqueID, _ string) (podFormalObservation, error) {
	f.readN.Add(1)
	if f.createN.Load() == 0 && f.mode != "legacy" {
		return podFormalObservation{}, nil
	}
	out := podFormalObservation{GID: "gid://shopify/Product/15", OpaqueID: key, MediaID: "gid://shopify/MediaImage/16", Draft: true, ImageSHA: f.image, ImageSize: f.size}
	if f.mode == "bad_media" {
		out.ImageSHA = collection.Digest("different image")
	}
	if f.afterRead != nil {
		f.afterRead()
	}
	return out, nil
}

func TestPODFormalOfflinePG(t *testing.T) {
	sha := expectedPODFixtureImageSHA(t)
	dsn, img, mode := os.Getenv("POD_FORMAL_DSN"), os.Getenv("POD_SELECTED_PNG"), os.Getenv("POD_FORMAL_MODE")
	if dsn == "" || img == "" || mode == "" {
		t.Skip("requires isolated PostgreSQL and local QA image")
	}
	cfg, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", cfg.Host)
	require.Equal(t, "pod_formal_fixture", cfg.Database)
	require.Equal(t, "pod_formal_owner", cfg.User)
	png, err := os.ReadFile(img)
	require.NoError(t, err)
	require.Equal(t, sha, fmt.Sprintf("%x", sha256.Sum256(png)))
	ctx := context.Background()
	open := func() *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { _ = pool.Close() })
		return db
	}
	first, second := open(), open()
	var n int
	require.NoError(t, first.Raw("SELECT count(*) FROM information_schema.tables WHERE table_schema='public'").Row().Scan(&n))
	require.Zero(t, n)
	for _, install := range []func(*gorm.DB) error{catalogstore.AutoMigrate, collectionstore.InstallSchema, prepstore.InstallSchema, recordstore.InstallSchema, effectsstore.InstallSchema, officialstore.InstallOfficialSchema} {
		require.NoError(t, install(first))
	}
	b := podFormalBinding{Owner: collection.Scope{OrganizationID: "org-fixture", ActorID: "actor-fixture", MemberID: "member-fixture"},
		Merchant:   storecenter.ProductMerchantBinding{Platform: storecenter.PlatformShopify, Site: "shopify", OrganizationID: "org-fixture", StoreID: uuid.NewString(), ApplicationID: "gid://shopify/App/13", ApplicationRevision: "shopify-admin-2026-10", Shopify: storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}, StoreVersion: 1, ConnectionRevision: 1, SupplierIdentityHash: collection.Digest("fixture-installation")},
		ProductKey: "user_input:" + collection.PODShopifyDraftSourcePlatform + ":" + uuid.NewString(), PublicationID: uuid.NewString(), SnapshotHash: collection.Digest("fixture-snapshot"), RecordHash: collection.Digest("fixture-record"), ImageSHA: sha, ImageSize: int64(len(png)), ShopGID: "gid://shopify/Shop/11", InstallationGID: "gid://shopify/AppInstallation/12", DefinitionGID: "gid://shopify/MetafieldDefinition/14", Version: 1}
	epoch := uuid.New()
	var permits atomic.Bool
	permits.Store(mode != "no_approval")
	auth := func(_ context.Context, _ *gorm.DB, got podFormalBinding) error {
		if !permits.Load() || got != b {
			return errPODFormalHold
		}
		return nil
	}
	one, two := podFormalJournal{db: first, authorize: auth}, podFormalJournal{db: second, authorize: auth}
	f := &podFormalFakeFixture{mode: mode, image: sha, size: b.ImageSize}
	if mode == "entropy" {
		one.entropy = bytes.NewReader(nil)
	}
	f.observePhase = func(want string) {
		// Separate PG client proves the state is committed before each fake effect.
		st, e := two.read(ctx, b, epoch)
		if e != nil || st.phase != want {
			t.Errorf("effect without independently visible intent: got %v err %v", st.phase, e)
		}
		if mode == "revoked" && want == "ticket" {
			permits.Store(false)
		}
	}
	_, err = one.read(ctx, b, epoch)
	require.ErrorIs(t, err, errPODFormalHold, "missing schema proof must deny")
	require.NoError(t, bootstrapPODFormal(ctx, first, b, epoch))
	if mode == "collision" {
		other := b
		other.ProductKey = "user_input:" + collection.PODShopifyDraftSourcePlatform + ":" + uuid.NewString()
		otherEffect, e := other.key()
		require.NoError(t, e)
		seeded := bytes.Repeat([]byte{0x7a}, 32)
		require.NoError(t, first.Exec("INSERT INTO pod_formal_offline.bootstrap(effect,epoch,binding,contract) VALUES(?,?,?,2)", otherEffect, epoch, other.bootstrapHash()).Error)
		require.NoError(t, first.Exec("INSERT INTO pod_formal_offline.effects(effect,phase,binding,opaque_id) VALUES(?,?,?,?)", otherEffect, "ticket", collection.Digest(other), fmt.Sprintf("%x", seeded)).Error)
		one.entropy = bytes.NewReader(seeded)
	}
	if mode == "old_contract" {
		require.NoError(t, first.Exec("ALTER TABLE pod_formal_offline.bootstrap RENAME COLUMN contract TO previous_contract").Error)
	}
	if mode == "complete" {
		var wg sync.WaitGroup
		for _, j := range []podFormalJournal{one, two} {
			wg.Add(1)
			go func() { defer wg.Done(); _, _ = runPODFormal(ctx, j, b, epoch, f, png) }()
		}
		wg.Wait()
	} else {
		_, err = runPODFormal(ctx, one, b, epoch, f, png)
		require.ErrorIs(t, err, errPODFormalHold)
	}
	pool, err := first.DB()
	require.NoError(t, err)
	require.NoError(t, pool.Close())
	restarted := podFormalJournal{db: open(), authorize: auth}
	id, err := runPODFormal(ctx, restarted, b, epoch, f, png)
	want := map[string][3]int32{
		"complete": {1, 1, 1}, "lost_ticket": {1, 0, 0}, "lost_bytes": {1, 1, 0}, "lost_ack": {1, 1, 1},
		"invalid_ack": {1, 1, 1}, "bad_media": {1, 1, 1}, "legacy": {0, 0, 0}, "entropy": {0, 0, 0}, "collision": {0, 0, 0}, "old_contract": {0, 0, 0}, "revoked": {1, 0, 0}, "no_approval": {0, 0, 0},
	}[mode]
	require.Equal(t, want, [3]int32{f.ticketN.Load(), f.bytesN.Load(), f.createN.Load()})
	if mode == "complete" {
		require.NoError(t, err)
		require.Equal(t, "gid://shopify/Product/15", id)
		st, e := restarted.read(ctx, b, epoch)
		require.NoError(t, e)
		require.Equal(t, "confirmed", st.phase)
		require.Equal(t, "gid://shopify/MediaImage/16", st.mediaID)
		stored := st.opaque
		require.True(t, stored != (admin.PODOpaqueID{}), "no persistent opaque mapping")
		matched, er := two.read(ctx, b, epoch)
		require.NoError(t, er)
		require.True(t, matched.opaque == stored, "two pools disagree on durable opaque mapping")
		require.True(t, strings.Contains(fmt.Sprint(stored), "redacted"), "opaque identity formatting is not redacted")
		// Separate fresh synthetic effect in the same disposable v2 schema.
		other := b
		other.Merchant.Shopify.ShopKey = uuid.NewString()
		otherEffect, e := other.key()
		require.NoError(t, e)
		require.NoError(t, second.Exec("INSERT INTO pod_formal_offline.bootstrap(effect,epoch,binding,contract) VALUES(?,?,?,2)", otherEffect, epoch, other.bootstrapHash()).Error)
		otherJournal := podFormalJournal{db: second, authorize: func(_ context.Context, _ *gorm.DB, want podFormalBinding) error {
			if want != other {
				return errPODFormalHold
			}
			return nil
		}}
		require.NoError(t, otherJournal.advance(ctx, other, epoch, "", "ticket", "", ""))
		next, e := otherJournal.read(ctx, other, epoch)
		require.NoError(t, e)
		require.True(t, next.opaque != (admin.PODOpaqueID{}) && next.opaque != stored, "distinct scoped effect reused opaque mapping")
		f.afterRead = func() { permits.Store(false) }
		denied, e := runPODFormal(ctx, restarted, b, epoch, f, png)
		require.ErrorIs(t, e, errPODFormalHold)
		require.Empty(t, denied, "revoked while reading the confirmed draft; never release this GID")
		require.Equal(t, [3]int32{1, 1, 1}, [3]int32{f.ticketN.Load(), f.bytesN.Load(), f.createN.Load()})
		f.afterRead = nil
		permits.Store(true)
		drift := b
		drift.Version++
		effect, e := b.key()
		require.NoError(t, e)
		driftEffect, e := drift.key()
		require.NoError(t, e)
		require.Equal(t, effect, driftEffect)
		_, e = runPODFormal(ctx, restarted, drift, epoch, f, png)
		require.ErrorIs(t, e, errPODFormalHold)
	} else {
		require.ErrorIs(t, err, errPODFormalHold)
		require.Empty(t, id)
	}
	if mode == "entropy" || mode == "collision" || mode == "old_contract" {
		require.Zero(t, f.readN.Load(), "blocked first claim reached remote read")
		_, e := restarted.read(ctx, b, epoch)
		require.ErrorIs(t, e, errPODFormalHold, "reconnect reopened failed admission")
	}
	if mode == "lost_ack" || mode == "invalid_ack" || mode == "bad_media" {
		st, e := restarted.read(ctx, b, epoch)
		require.NoError(t, e)
		wantPhase := map[string]string{"lost_ack": "create", "invalid_ack": "ack_blocked", "bad_media": "ack"}[mode]
		require.Equal(t, wantPhase, st.phase)
	}
}
