package recordpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

const adoptedSheinDraftSchema = `CREATE TABLE IF NOT EXISTS public.listing_adopted_shein_drafts (
    organization_id varchar(128) NOT NULL, actor_id varchar(128) NOT NULL, member_id varchar(128) NOT NULL,
    item_id uuid NOT NULL, product_key varchar(128) NOT NULL, product_version bigint NOT NULL CHECK(product_version > 0),
    publication_id varchar(128) NOT NULL, apply_id varchar(128) NOT NULL,
    id uuid NOT NULL UNIQUE, digest varchar(64) NOT NULL CHECK(length(digest)=64),
    payload bytea NOT NULL CHECK(octet_length(payload) BETWEEN 1 AND 2097152),
    PRIMARY KEY(organization_id,actor_id,item_id,product_version),
    FOREIGN KEY(organization_id,actor_id,item_id) REFERENCES public.product_collection_items(organization_id,actor_id,id),
    FOREIGN KEY(organization_id,product_key,product_version) REFERENCES public.product_snapshot_versions(tenant_id,product_key,version)
)`

func InstallAdoptedSheinDraftSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return record.ErrUnavailable
	}
	return db.Exec(adoptedSheinDraftSchema).Error
}

func VerifyAdoptedSheinDraftSchema(ctx context.Context, db *gorm.DB) error {
	var valid bool
	result := db.WithContext(ctx).Raw(`SELECT
		to_regclass('public.listing_adopted_shein_drafts') IS NOT NULL
		AND (SELECT count(*) FROM pg_constraint WHERE conrelid=to_regclass('public.listing_adopted_shein_drafts') AND convalidated
			AND pg_get_constraintdef(oid) IN (
			'PRIMARY KEY (organization_id, actor_id, item_id, product_version)',
			'UNIQUE (id)',
			'FOREIGN KEY (organization_id, actor_id, item_id) REFERENCES product_collection_items(organization_id, actor_id, id)',
			'FOREIGN KEY (organization_id, product_key, product_version) REFERENCES product_snapshot_versions(tenant_id, product_key, version)',
			'CHECK ((product_version > 0))',
			'CHECK ((length((digest)::text) = 64))',
			'CHECK (((octet_length(payload) >= 1) AND (octet_length(payload) <= 2097152)))'
			)) = 7`).Scan(&valid)
	if result.Error != nil || !valid {
		return record.ErrUnavailable
	}
	return db.WithContext(ctx).Exec(`SELECT organization_id,actor_id,member_id,item_id,product_key,product_version,publication_id,apply_id,id,digest,payload
		FROM public.listing_adopted_shein_drafts LIMIT 0`).Error
}

type AdoptedSheinDraftRepository struct{ db *gorm.DB }

func NewAdoptedSheinDraftRepository(db *gorm.DB) *AdoptedSheinDraftRepository {
	return &AdoptedSheinDraftRepository{db: db}
}

type adoptedSheinRow struct {
	ID, MemberID, ProductKey, PublicationID, ApplyID, Digest string
	Payload                                                  []byte
}

func (r *AdoptedSheinDraftRepository) ReadAdoptedSheinDraft(ctx context.Context, source record.AdoptedSheinSource) (record.AdoptedSheinDraft, error) {
	return readAdoptedSheinDraft(ctx, r.db, source)
}

func readAdoptedSheinDraft(ctx context.Context, db *gorm.DB, source record.AdoptedSheinSource) (record.AdoptedSheinDraft, error) {
	var row adoptedSheinRow
	res := db.WithContext(ctx).Raw(`SELECT id,member_id,product_key,publication_id,apply_id,digest,payload FROM public.listing_adopted_shein_drafts
		WHERE organization_id=? AND actor_id=? AND item_id=? AND product_version=?`,
		source.Scope.OrganizationID, source.Scope.ActorID, source.ItemID, source.Version).Scan(&row)
	if res.Error != nil {
		return record.AdoptedSheinDraft{}, record.ErrUnavailable
	}
	if res.RowsAffected == 0 {
		return record.AdoptedSheinDraft{}, record.ErrNotFound
	}
	if row.MemberID != source.Scope.MemberID || row.ProductKey != source.ProductKey || row.PublicationID != source.PublicationID || row.ApplyID != source.ApplyID {
		return record.AdoptedSheinDraft{}, record.ErrForbidden
	}
	var doc record.AdoptedSheinCopy
	if !collection.ValidID(row.ID) || len(row.Payload) > record.MaxPayloadBytes || json.Unmarshal(row.Payload, &doc) != nil {
		return record.AdoptedSheinDraft{}, record.ErrUnavailable
	}
	expected, err := record.AdoptedSheinDigest(source, doc)
	if err != nil || row.Digest != expected {
		return record.AdoptedSheinDraft{}, record.ErrUnavailable
	}
	return record.AdoptedSheinDraft{ID: row.ID, Preview: doc, Digest: row.Digest}, nil
}

func (r *AdoptedSheinDraftRepository) SaveAdoptedSheinDraft(ctx context.Context, source record.AdoptedSheinSource, digest string, authorize func(context.Context) error, project func(context.Context) (record.AdoptedSheinCopy, error)) (record.AdoptedSheinDraft, error) {
	var saved record.AdoptedSheinDraft
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Match the lock order used by Collection move/archive/revision.
		var id string
		batch := tx.Raw(`SELECT id FROM public.product_collection_batches WHERE organization_id=? AND actor_id=? AND id=? AND archived_at IS NULL FOR SHARE`,
			source.Scope.OrganizationID, source.Scope.ActorID, source.BatchID).Scan(&id)
		if batch.Error != nil {
			return record.ErrUnavailable
		}
		if batch.RowsAffected != 1 {
			return record.ErrNotFound
		}
		item := tx.Raw(`SELECT id FROM public.product_collection_items WHERE organization_id=? AND actor_id=? AND member_id=?
			AND id=? AND batch_id=? AND product_key=? AND source_kind='own' AND archived_at IS NULL FOR SHARE`,
			source.Scope.OrganizationID, source.Scope.ActorID, source.Scope.MemberID, source.ItemID, source.BatchID, source.ProductKey).Scan(&id)
		if item.Error != nil {
			return record.ErrUnavailable
		}
		if item.RowsAffected != 1 {
			return record.ErrNotFound
		}
		if err := authorize(ctx); err != nil {
			return err
		}

		match := func() error {
			if saved.Digest != digest {
				return record.ErrConflict
			}
			return authorize(ctx)
		}
		var err error
		saved, err = readAdoptedSheinDraft(ctx, tx, source)
		if err == nil {
			return match()
		}
		if !errors.Is(err, record.ErrNotFound) {
			return err
		}

		doc, err := project(ctx)
		if err != nil {
			return err
		}
		actual, err := record.AdoptedSheinDigest(source, doc)
		if err != nil {
			return err
		}
		if actual != digest {
			return record.ErrConflict
		}
		data, err := json.Marshal(doc)
		if err != nil {
			return record.ErrUnavailable
		}
		if err := authorize(ctx); err != nil {
			return err
		}
		id = collection.StableID(source.Scope.OrganizationID, source.Scope.ActorID, "adopted-shein-local-draft", source.ItemID, strconv.FormatUint(source.Version, 10))
		if err := tx.Exec(`INSERT INTO public.listing_adopted_shein_drafts
			(organization_id,actor_id,member_id,item_id,product_key,product_version,publication_id,apply_id,id,digest,payload)
			VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT (organization_id,actor_id,item_id,product_version) DO NOTHING`,
			source.Scope.OrganizationID, source.Scope.ActorID, source.Scope.MemberID, source.ItemID, source.ProductKey,
			source.Version, source.PublicationID, source.ApplyID, id, digest, data).Error; err != nil {
			return record.ErrUnavailable
		}
		saved, err = readAdoptedSheinDraft(ctx, tx, source)
		if err != nil {
			return err
		}
		return match()
	})
	if err != nil {
		return record.AdoptedSheinDraft{}, err
	}
	return saved, nil
}
