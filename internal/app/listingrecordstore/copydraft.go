package recordpersistence

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	copydraftstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/copydraft"
	"time"

	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

type CopyDraftRepository struct {
	db          *gorm.DB
	ruleCapture bool
}

func NewCopyDraftRepository(ctx context.Context, db *gorm.DB) (*CopyDraftRepository, error) {
	if err := copydraftstore.VerifySchema(ctx, db); err != nil {
		return nil, preparation.ErrUnavailable
	}
	return &CopyDraftRepository{db: db}, nil
}

type copyDraftRow struct {
	OrganizationID, ActorID, MemberID                       string
	ItemID, ProductKey, StoreID, Market, Platform, Language string
	ID, CommandKey, InputHash, TargetProof                  string
	SourceReceiptID                                         string
	SourceVersion                                           uint64
	Revision                                                int64
	OriginJSON, ContentJSON                                 []byte
	OriginHash, ContentHash                                 string
	CreatedAt                                               time.Time
}

const copyDraftTable = "public." + copydraftstore.Table

const copyDraftOwnerWhere = "organization_id=? AND actor_id=? AND member_id=?"

func copyDraftOwnerArgs(scope collection.Scope) []any {
	return []any{scope.OrganizationID, scope.ActorID, scope.MemberID}
}

func getCopyDraft(tx *gorm.DB, where string, args ...any) (copydraft.Revision, error) {
	var r copyDraftRow
	err := tx.Table(copyDraftTable).Select(copydraftstore.Columns).Where(where, args...).Order("revision DESC").Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return copydraft.Revision{}, preparation.ErrNotFound
	}
	if err != nil {
		return copydraft.Revision{}, preparation.ErrUnavailable
	}
	v := copydraft.Revision{Target: copydraft.Target{Scope: collection.Scope{OrganizationID: r.OrganizationID, ActorID: r.ActorID, MemberID: r.MemberID},
		ItemID: r.ItemID, ProductKey: r.ProductKey, StoreID: r.StoreID}, ID: r.ID, CommandKey: r.CommandKey, InputHash: r.InputHash, TargetProof: r.TargetProof, Revision: r.Revision, CreatedAt: r.CreatedAt.UTC()}
	var document copydraft.Document
	content := json.NewDecoder(bytes.NewReader(r.ContentJSON))
	content.DisallowUnknownFields()
	if r.Platform != copydraft.Platform || r.Market != copydraft.Market || r.Language != copydraft.Language ||
		len(r.OriginJSON) > 4096 || len(r.ContentJSON) > 65536 || json.Unmarshal(r.OriginJSON, &v.Origin) != nil || content.Decode(&document) != nil ||
		v.Origin.ProductVersion != r.SourceVersion || v.Origin.ReceiptID != r.SourceReceiptID || collection.Digest(v.Origin) != r.OriginHash ||
		collection.Digest(document) != r.ContentHash {
		return copydraft.Revision{}, preparation.ErrUnavailable
	}
	v.Content, v.LocalReview = document.Text, document.LocalReview
	if !v.Valid() {
		return copydraft.Revision{}, preparation.ErrUnavailable
	}
	return v, nil
}
func latestCopyDraft(tx *gorm.DB, t copydraft.Target) (copydraft.Revision, error) {
	return getCopyDraft(tx, copyDraftOwnerWhere+" AND item_id=? AND product_key=? AND platform=? AND store_id=? AND market=? AND language=?",
		append(copyDraftOwnerArgs(t.Scope), t.ItemID, t.ProductKey, copydraft.Platform, t.StoreID, copydraft.Market, copydraft.Language)...)
}
func commandCopyDraft(tx *gorm.DB, scope collection.Scope, key string) (copydraft.Revision, error) {
	return getCopyDraft(tx, copyDraftOwnerWhere+" AND command_key=?", append(copyDraftOwnerArgs(scope), key)...)
}
func (r *CopyDraftRepository) Latest(ctx context.Context, t copydraft.Target) (copydraft.Revision, error) {
	if ctx == nil || r == nil || r.db == nil || !t.Valid() {
		return copydraft.Revision{}, preparation.ErrInvalid
	}
	return latestCopyDraft(r.db.WithContext(ctx), t)
}
func (r *CopyDraftRepository) Command(ctx context.Context, scope collection.Scope, key string) (copydraft.Revision, error) {
	if ctx == nil || r == nil || r.db == nil || scope.Validate() != nil || !collection.ValidID(key) {
		return copydraft.Revision{}, preparation.ErrInvalid
	}
	return commandCopyDraft(r.db.WithContext(ctx), scope, key)
}

func lockCopyDraft(ctx context.Context, tx *gorm.DB, c copydraft.Commit) error {
	sc, item, o := c.Target.Scope, c.Item, c.Origin
	var id string
	match := func(q string, args ...any) error {
		result := tx.WithContext(ctx).Raw(q, args...).Scan(&id)
		if result.Error != nil {
			return preparation.ErrUnavailable
		}
		if result.RowsAffected != 1 {
			return preparation.ErrConflict
		}
		return nil
	}
	// Same batch -> item order as the Collection owner. Both and the Catalog
	// head remain pinned until this transaction ends, without updating them.
	if err := match(`SELECT id FROM public.product_collection_batches WHERE organization_id=? AND actor_id=? AND member_id=? AND id=? AND archived_at IS NULL FOR SHARE`,
		append(copyDraftOwnerArgs(sc), item.BatchID)...); err != nil {
		return err
	}
	if err := match(`SELECT id FROM public.product_collection_items
		WHERE organization_id=? AND actor_id=? AND member_id=? AND id=? AND batch_id=? AND archived_at IS NULL
		AND source_kind='own' AND product_key=? AND publication_id=? AND original_version=? AND source_operation_id=? AND revision=? FOR SHARE`,
		append(copyDraftOwnerArgs(sc), item.ID, item.BatchID, c.Target.ProductKey, item.Source.PublicationID, item.Source.Version, item.Source.OperationID, item.Revision)...); err != nil {
		return err
	}
	if err := match(`SELECT product_key FROM public.product_snapshot_heads
		WHERE tenant_id=? AND product_key=? AND current_version=? AND publication_id=? FOR SHARE`,
		sc.OrganizationID, c.Target.ProductKey, o.ProductVersion, o.PublicationID); err != nil {
		return err
	}
	// Use the same private, retained source and local accepted Shopify receipt
	// in this transaction. They are immutable for the runtime role.
	return match(`SELECT s.id FROM public.listing_preparation_sources s
		JOIN public.listing_target_records t ON (t.organization_id,t.actor_id,t.member_id,t.source_id)=(s.organization_id,s.actor_id,s.member_id,s.id)
		JOIN public.listing_submission_official_intents i ON (i.organization_id,i.actor_id,i.member_id,i.record_id)=(t.organization_id,t.actor_id,t.member_id,t.id)
		JOIN public.listing_submission_official_receipts r ON (r.organization_id,r.actor_id,r.member_id,r.intent_key)=(i.organization_id,i.actor_id,i.member_id,i.intent_key)
		WHERE s.organization_id=? AND s.actor_id=? AND s.member_id=? AND s.id=? AND s.collection_item_id=?
		AND s.source_kind='own' AND s.product_key=? AND s.publication_id=? AND s.original_version=? AND s.source_operation_id=?
		AND t.id=? AND t.revision=? AND t.site='shopify' AND t.purpose='standard'
		AND r.attempt_id=? AND r.kind='publish' AND i.kind='publish'`, append(copyDraftOwnerArgs(sc), o.SourceID, item.ID, c.Target.ProductKey,
		item.Source.PublicationID, item.Source.Version, item.Source.OperationID, o.RecordID, o.RecordRevision, o.ReceiptID)...)
}

func copyDraftLock(tx *gorm.DB, prefix, key string) error {
	if tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", prefix+key).Error != nil {
		return preparation.ErrUnavailable
	}
	return nil
}
func (r *CopyDraftRepository) Append(ctx context.Context, c copydraft.Commit) (copydraft.Revision, error) {
	if ctx == nil || r == nil || r.db == nil || !c.Valid() {
		return copydraft.Revision{}, preparation.ErrInvalid
	}
	var result copydraft.Revision
	t := c.Target
	hash := c.RequestHash()
	var insertStarted bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Fixed acquisition order prevents command reuse from racing a different
		// target. The unique constraints are the final duplicate-effect fence.
		if err := copyDraftLock(tx, "listing-copy-command:", copydraft.ID(t.Scope, c.Key)); err != nil {
			return err
		}
		old, err := commandCopyDraft(tx, t.Scope, c.Key)
		if err == nil {
			if old.Target != t || old.InputHash != hash || old.TargetProof != c.Input.TargetProof {
				return preparation.ErrConflict
			}
			result = old
			return c.CheckAccess(ctx)
		}
		if !errors.Is(err, preparation.ErrNotFound) {
			return err
		}
		if err = copyDraftLock(tx, "listing-copy-target:", t.ID()); err != nil {
			return err
		}
		head, err := latestCopyDraft(tx, t)
		switch {
		case err == nil:
			if head.Revision != c.Input.ExpectedRevision || head.Origin != c.Origin || head.TargetProof != c.Input.TargetProof {
				return preparation.ErrConflict
			}
		case errors.Is(err, preparation.ErrNotFound):
			if c.Input.ExpectedRevision != 0 {
				return preparation.ErrConflict
			}
		default:
			return err
		}
		if c.Review != nil && (head.ID != c.Review.Input.DraftID || head.Content != c.Input.Content) {
			return preparation.ErrConflict
		}
		if err = lockCopyDraft(ctx, tx, c); err != nil {
			return err
		}
		checkRetainedRule := func() error {
			if c.Review == nil {
				return nil
			}
			now := time.Now().UTC()
			rule := c.Review.Rule
			if !rule.Fresh(now) {
				return preparation.ErrConflict
			}
			// A captured rule, including one that is no longer admissible,
			// exclusively owns this draft lineage and category. Never fall
			// through to a former formal Target candidate in that case.
			if r.ruleCapture {
				captured, x := latestCaptureType(tx, head.RuleSlot(), rule.ProductType)
				if x == nil {
					dbNow, x := ruleDBTime(tx)
					if x != nil {
						return x
					}
					if captured.Rule != rule || !captured.Rule.Fresh(dbNow) || captured.BindingHash != c.Review.RuleBindingHash {
						return preparation.ErrConflict
					}
					return nil
				}
				if !errors.Is(x, preparation.ErrNotFound) {
					return x
				}
			}
			same, lookup := recordstore.ReadWalmartRuleRecordIDs(ctx, tx, t.Scope, recordstore.WalmartRuleHistoryQuery{StoreID: t.StoreID,
				Version: rule.Version, ProductType: rule.ProductType, NotBefore: now.Add(-copydraft.RuleUseWindow)})
			if lookup != nil {
				return preparation.ErrUnavailable
			}
			if len(same) != 1 || same[0] != rule.ID {
				return preparation.ErrConflict
			}
			return nil
		}
		if err = checkRetainedRule(); err != nil {
			return err
		}
		result = copydraft.Revision{Target: t, Origin: c.Origin, ID: copydraft.ID(t.Scope, c.Key), CommandKey: c.Key, InputHash: hash, TargetProof: c.Input.TargetProof,
			Revision: c.Input.ExpectedRevision + 1, Content: c.Input.Content, LocalReview: c.Review, CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
		if copydraft.ValidateDocument(result) != nil {
			return preparation.ErrInvalid
		}
		origin, _ := json.Marshal(result.Origin)
		content, _ := json.Marshal(result.Document())
		insertStarted = true
		insert := tx.Exec("INSERT INTO "+copyDraftTable+" ("+copydraftstore.Columns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?::jsonb,?::jsonb,?,?,?)",
			append(copyDraftOwnerArgs(t.Scope), t.ItemID, t.ProductKey, copydraft.Platform, t.StoreID, copydraft.Market, copydraft.Language,
				result.ID, result.CommandKey, result.InputHash, result.TargetProof, result.Origin.ReceiptID, result.Origin.ProductVersion, result.Revision,
				string(origin), string(content), collection.Digest(result.Origin), collection.Digest(result.Document()), result.CreatedAt)...)
		if insert.Error != nil {
			return insert.Error
		}
		if insert.RowsAffected != 1 {
			return copydraft.ErrUnknown
		}
		if err = c.CheckAccess(ctx); err != nil {
			return err
		}
		return checkRetainedRule()
	})
	if err != nil {
		if errors.Is(err, preparation.ErrConflict) || errors.Is(err, preparation.ErrInvalid) || errors.Is(err, preparation.ErrForbidden) || errors.Is(err, preparation.ErrUnavailable) {
			return copydraft.Revision{}, err
		}
		if insertStarted {
			return copydraft.Revision{}, copydraft.ErrUnknown
		}
		return copydraft.Revision{}, preparation.ErrUnavailable
	}
	return result, nil
}

var _ copydraft.Repository = (*CopyDraftRepository)(nil)
