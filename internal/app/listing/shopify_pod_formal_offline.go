//go:build podformaloffline

package listingapp

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"regexp"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var errPODFormalHold = errors.New("POD offline effect held")

// All values come from the same synthetic, version-pinned owner fixture.
// The effect excludes version and install generation, preventing new attempts
// from escaping an older sticky attempt for the same canonical product/shop.
type podFormalBinding struct {
	Owner                                                                                                  collection.Scope
	Merchant                                                                                               storecenter.ProductMerchantBinding
	ProductKey, PublicationID, SnapshotHash, RecordHash, ImageSHA, ShopGID, InstallationGID, DefinitionGID string
	Version                                                                                                uint64
	ImageSize                                                                                              int64
}

func (b podFormalBinding) key() (string, error) {
	t, err := submission.ShopifyDraftTarget(b.Merchant, b.ProductKey)
	if err != nil || b.Owner.OrganizationID != b.Merchant.OrganizationID ||
		!collection.IsPODShopifyDraftProductKey(b.ProductKey) || b.Owner.ActorID == "" || b.Owner.MemberID == "" ||
		b.Version < 1 || b.ImageSize < 1 || b.PublicationID == "" || len(b.SnapshotHash) != 64 || len(b.ImageSHA) != 64 ||
		b.ShopGID == "" || b.InstallationGID == "" || b.DefinitionGID == "" {
		return "", errPODFormalHold
	}
	return t.SubjectID, nil
}

type podFormalJournal struct {
	db *gorm.DB
	// Supplied by the isolated product/store owners. It must read inside tx
	// and reject if any authorization, target head or private artifact drifted.
	authorize func(context.Context, *gorm.DB, podFormalBinding) error
}

const podFormalSchema = `CREATE SCHEMA pod_formal_offline;
CREATE TABLE pod_formal_offline.bootstrap (effect text PRIMARY KEY, epoch uuid NOT NULL, binding text NOT NULL);
CREATE TABLE pod_formal_offline.effects (
 effect text PRIMARY KEY REFERENCES pod_formal_offline.bootstrap(effect),
 binding text NOT NULL,
phase text NOT NULL CHECK(phase IN ('ticket','bytes','create','ack','confirmed','ack_blocked')),
 ack text NOT NULL DEFAULT '',
 media_id text NOT NULL DEFAULT '',
 CHECK ((phase='confirmed') = (media_id<>'')),
 CHECK ((phase IN ('ack','confirmed')) = (ack<>''))
);`

// No standard initializer or serving role invokes this bootstrap. Its witness
// is durably tied to the exact candidate and epoch before any target is saved.
func (b podFormalBinding) bootstrapHash() string {
	b.RecordHash = ""
	return collection.Digest(b)
}

func bootstrapPODFormal(ctx context.Context, db *gorm.DB, b podFormalBinding, epoch uuid.UUID) error {
	effect, err := b.key()
	if err != nil || epoch == uuid.Nil {
		return errPODFormalHold
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := shopifyguard.CheckRetainedChannelHistory(tx); err != nil {
			return err
		}
		if err := shopifyguard.InstallChannelSchema(tx); err != nil {
			return err
		}
		if err := tx.Exec(podFormalSchema).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO pod_formal_offline.bootstrap(effect,epoch,binding) VALUES(?,?,?)", effect, epoch, b.bootstrapHash()).Error
	})
}

type podFormalState struct{ phase, ack, mediaID string }

func (j podFormalJournal) transact(ctx context.Context, b podFormalBinding, epoch uuid.UUID, write bool, op func(*gorm.DB, string, podFormalState) error) error {
	effect, err := b.key()
	if err != nil || j.authorize == nil || epoch == uuid.Nil || len(b.RecordHash) != 64 {
		return errPODFormalHold
	}
	return shopifyguard.RequireIsolated(j.db).WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		// Stable owner guard, including the source restriction on every write.
		if write {
			err = shopifyguard.Check(tx, b.Owner.OrganizationID, b.Merchant.Shopify.ShopKey, b.Merchant.ConnectionRevision, b.ProductKey)
		} else {
			err = shopifyguard.Visible(tx, b.Owner.OrganizationID, b.Merchant.Shopify.ShopKey, b.Merchant.ConnectionRevision)
		}
		if err != nil {
			return errPODFormalHold
		}
		if err = j.authorize(ctx, tx, b); err != nil {
			return errPODFormalHold
		}
		var proof bool
		if tx.Raw("SELECT EXISTS (SELECT 1 FROM pod_formal_offline.bootstrap WHERE effect=? AND epoch=? AND binding=?)", effect, epoch, b.bootstrapHash()).Row().Scan(&proof) != nil || !proof {
			return errPODFormalHold
		}
		var st podFormalState
		var savedBinding string
		err := tx.Raw("SELECT phase,ack,media_id,binding FROM pod_formal_offline.effects WHERE effect=?", effect).Row().Scan(&st.phase, &st.ack, &st.mediaID, &savedBinding)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return errPODFormalHold
		}
		if err == nil && savedBinding != collection.Digest(b) {
			return errPODFormalHold
		}
		return op(tx, effect, st)
	})
}

func (j podFormalJournal) read(ctx context.Context, b podFormalBinding, e uuid.UUID) (st podFormalState, err error) {
	err = j.transact(ctx, b, e, false, func(_ *gorm.DB, _ string, v podFormalState) error { st = v; return nil })
	return
}

func (j podFormalJournal) advance(ctx context.Context, b podFormalBinding, e uuid.UUID, from, to, ack, mediaID string) error {
	valid := (from == "" && to == "ticket") || (from == "ticket" && to == "bytes") || (from == "bytes" && to == "create") || (from == "create" && to == "ack" && ack != "") || (from == "ack" && to == "confirmed" && ack != "") || (from == "create" && to == "ack_blocked" && ack == "")
	if !valid || (to == "confirmed") != podFormalMediaGID.MatchString(mediaID) {
		return errPODFormalHold
	}
	return j.transact(ctx, b, e, true, func(tx *gorm.DB, effect string, st podFormalState) error {
		if st.phase != from || from == "ack" && st.ack != ack {
			return errPODFormalHold
		}
		var update *gorm.DB
		if from == "" {
			// Reuse the existing dispatch slot as a stable durable first-send witness.
			// Extra storage is needed only for the phases and ACK not in that schema.
			if err := shopifyguard.AdmitDispatch(tx, shopifyguard.Dispatch{
				Organization: b.Owner.OrganizationID, ShopKey: b.Merchant.Shopify.ShopKey, Generation: b.Merchant.ConnectionRevision,
				AttemptID: uuid.NewSHA1(uuid.NameSpaceURL, []byte(effect)).String(), Epoch: 1,
			}); err != nil {
				return errPODFormalHold
			}
			update = tx.Exec("INSERT INTO pod_formal_offline.effects(effect,phase,binding) VALUES(?,?,?) ON CONFLICT DO NOTHING", effect, to, collection.Digest(b))
		} else {
			update = tx.Exec("UPDATE pod_formal_offline.effects SET phase=?,ack=?,media_id=? WHERE effect=? AND phase=?", to, ack, mediaID, effect, from)
		}
		if update.Error != nil || update.RowsAffected != 1 {
			return errPODFormalHold
		}
		return nil
	})
}

type podFormalObservation struct {
	GID, SourceKey, MediaID string
	Draft                   bool
	ImageSize               int64
	ImageSHA                string
}

type podFormalFake interface {
	ticket(context.Context) error
	bytes(context.Context, []byte) error
	create(context.Context) (string, error)
	read(context.Context, string, string) (podFormalObservation, error)
}

func reconcilePODFormal(ctx context.Context, j podFormalJournal, b podFormalBinding, e uuid.UUID, f podFormalFake) (string, error) {
	st, err := j.read(ctx, b, e)
	if err != nil || (st.phase != "create" && st.phase != "ack" && st.phase != "confirmed") {
		return "", errPODFormalHold
	}
	key, err := submission.ShopifyDraftSourceKey(b.Merchant, b.ProductKey)
	if err != nil {
		return "", errPODFormalHold
	}
	r, err := f.read(ctx, key, st.ack)
	// Without a persisted ACK a same-key discovery is diagnostic only; the
	// original effect remains held and no retry/automatic claim is permitted.
	if err != nil || st.ack == "" || r.GID != st.ack || r.SourceKey != key || !r.Draft || r.ImageSize != b.ImageSize || r.ImageSHA != b.ImageSHA || !podFormalMediaGID.MatchString(r.MediaID) || st.phase == "confirmed" && st.mediaID != r.MediaID {
		return "", errPODFormalHold
	}
	if st.phase == "ack" && j.advance(ctx, b, e, "ack", "confirmed", st.ack, r.MediaID) != nil {
		return "", errPODFormalHold
	}
	// The observation can outlive a permission or binding revision. Recheck
	// immediately before releasing even an already-confirmed result.
	current, err := j.read(ctx, b, e)
	if err != nil || current.phase != "confirmed" || current.ack != st.ack || current.mediaID != r.MediaID {
		return "", errPODFormalHold
	}
	return st.ack, nil
}

var podFormalMediaGID = regexp.MustCompile(`^gid://shopify/MediaImage/[1-9][0-9]{0,19}$`)
var podFormalProductGID = regexp.MustCompile(`^gid://shopify/Product/[1-9][0-9]{0,19}$`)

func runPODFormal(ctx context.Context, j podFormalJournal, b podFormalBinding, e uuid.UUID, f podFormalFake, approvedPNG []byte) (string, error) {
	sum := sha256.Sum256(approvedPNG)
	if int64(len(approvedPNG)) != b.ImageSize || hex.EncodeToString(sum[:]) != b.ImageSHA {
		return "", errPODFormalHold
	}
	st, err := j.read(ctx, b, e)
	if err != nil {
		return "", errPODFormalHold
	}
	if st.phase != "" {
		return reconcilePODFormal(ctx, j, b, e, f)
	}
	// Preflight can block a preexisting product. It is not authorization; the
	// first effect still requires the persisted bootstrap and transactional lock.
	key, err := submission.ShopifyDraftSourceKey(b.Merchant, b.ProductKey)
	if err != nil {
		return "", errPODFormalHold
	}
	prior, err := f.read(ctx, key, "")
	if err != nil || prior != (podFormalObservation{}) {
		return "", errPODFormalHold
	}
	if j.advance(ctx, b, e, "", "ticket", "", "") != nil || f.ticket(ctx) != nil {
		return "", errPODFormalHold
	}
	if j.advance(ctx, b, e, "ticket", "bytes", "", "") != nil || f.bytes(ctx, approvedPNG) != nil {
		return "", errPODFormalHold
	}
	if j.advance(ctx, b, e, "bytes", "create", "", "") != nil {
		return "", errPODFormalHold
	}
	gid, err := f.create(ctx)
	if gid != "" && !podFormalProductGID.MatchString(gid) {
		_ = j.advance(ctx, b, e, "create", "ack_blocked", "", "")
		return "", errPODFormalHold
	}
	if err != nil || gid == "" || j.advance(ctx, b, e, "create", "ack", gid, "") != nil {
		return "", errPODFormalHold
	}
	return reconcilePODFormal(ctx, j, b, e, f)
}
