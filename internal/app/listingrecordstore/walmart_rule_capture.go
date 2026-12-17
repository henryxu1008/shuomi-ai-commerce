package recordpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	storage "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/copydraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

const ruleEvidenceTable = "public." + storage.RuleCaptureTable
const ruleMeta = `command_key,claim_sequence,record_id,target_id,lineage_hash,draft_id,revision,product_type,spec_version,binding_hash,input_hash,state,created_at,observed_at,rule_hash,raw_hash`
const currentRuleMeta = ruleMeta + ", (observed_at<=statement_timestamp() AND observed_at>statement_timestamp()-INTERVAL '24 hours') AS db_fresh"

// An explicit isolated assembly can use this constructor. The ordinary
// listing application never installs, grants or enables the rule capture.
func NewCopyDraftRepositoryWithRuleCapture(ctx context.Context, db *gorm.DB) (*CopyDraftRepository, error) {
	r, e := NewCopyDraftRepository(ctx, db)
	if e != nil {
		return nil, e
	}
	if storage.VerifyRuleCaptureSchema(ctx, db) != nil || storage.VerifyRuleCaptureRuntime(ctx, db) != nil {
		return nil, preparation.ErrUnavailable
	}
	r.ruleCapture = true
	return r, nil
}

type ruleCaptureRow struct {
	DBFresh                                                 bool
	CommandKey, RecordID, TargetID, LineageHash, DraftID    string
	ProductType, SpecVersion, BindingHash, InputHash, State string
	RuleHash, RawHash                                       string
	Revision                                                int64
	ClaimSequence                                           int64
	CreatedAt, ObservedAt                                   time.Time
	HeaderJSON, SchemaBytes                                 []byte
}

func (row ruleCaptureRow) ref() copydraft.CapturedRuleRef {
	return copydraft.CapturedRuleRef{DBFresh: row.DBFresh, Rule: copydraft.RuleRef{ID: row.RecordID, ProductType: row.ProductType, Version: row.SpecVersion, ObservedAt: row.ObservedAt.UTC(), Hash: row.RuleHash}, BindingHash: row.BindingHash}
}
func (row ruleCaptureRow) command(slot copydraft.RuleSlot, now time.Time) (copydraft.RuleCaptureState, error) {
	if row.TargetID != slot.Target.ID() || row.LineageHash != slot.Lineage {
		return copydraft.RuleCaptureState{}, preparation.ErrNotFound
	}
	in := copydraft.RuleCaptureInput{DraftID: row.DraftID, ExpectedRevision: row.Revision, ProductType: row.ProductType, Version: row.SpecVersion}
	if !in.Valid() || row.ClaimSequence < 1 || !collection.ValidID(row.CommandKey) || !copydraft.ValidProof(row.BindingHash) || !copydraft.ValidProof(row.InputHash) || row.CreatedAt.IsZero() {
		return copydraft.RuleCaptureState{}, preparation.ErrUnavailable
	}
	out := copydraft.RuleCaptureState{ItemID: slot.Target.ItemID, StoreID: slot.Target.StoreID, Key: row.CommandKey, DraftID: row.DraftID, Revision: row.Revision, ProductType: row.ProductType, State: row.State}
	switch row.State {
	case copydraft.RuleStored:
		v := row.ref().Rule
		if !v.Valid() {
			return copydraft.RuleCaptureState{}, preparation.ErrUnavailable
		}
		out.Rule = &v
	case copydraft.RulePending:
		if !now.Before(row.CreatedAt.Add(copydraft.RuleClaimWindow)) {
			out.State = copydraft.RuleNotSaved
		}
	case copydraft.RuleNotSaved:
	default:
		return copydraft.RuleCaptureState{}, preparation.ErrUnavailable
	}
	return out, nil
}
func ruleDBTime(tx *gorm.DB) (time.Time, error) {
	var now time.Time
	if tx.Raw("SELECT clock_timestamp()").Row().Scan(&now) != nil || now.IsZero() {
		return time.Time{}, preparation.ErrUnavailable
	}
	return now.UTC().Truncate(time.Microsecond), nil
}
func slotClause(db *gorm.DB, s copydraft.RuleSlot) *gorm.DB {
	return db.Table(ruleEvidenceTable).Where(copyDraftOwnerWhere+" AND target_id=? AND lineage_hash=?", append(copyDraftOwnerArgs(s.Target.Scope), s.Target.ID(), s.Lineage)...)
}
func getRuleCommand(tx *gorm.DB, t collection.Scope, key string) (ruleCaptureRow, error) {
	var row ruleCaptureRow
	err := tx.Table(ruleEvidenceTable).Select(ruleMeta).Where(copyDraftOwnerWhere+" AND command_key=?", append(copyDraftOwnerArgs(t), key)...).Order("phase DESC").Take(&row).Error
	return row, ruleDBError(err)
}
func ruleDBError(e error) error {
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return preparation.ErrNotFound
	}
	if e != nil {
		return preparation.ErrUnavailable
	}
	return nil
}
func captureLock(tx *gorm.DB, s copydraft.RuleSlot, commandID string) error {
	if commandID != "" {
		if e := copyDraftLock(tx, "listing-copy-rule-command:", commandID); e != nil {
			return e
		}
	}
	return copyDraftLock(tx, "listing-copy-target:", s.Target.ID())
}

// Called after the same per-target lock used by copy edits and confirmation.
// Only Product rows are locked; a store authority is not queried with a Store
// lock held. The check callback must not acquire those Product row locks.
func pinRuleCapture(ctx context.Context, tx *gorm.DB, c copydraft.RuleCaptureClaim) error {
	head, e := latestCopyDraft(tx, c.Head.Target)
	if e != nil {
		return e
	}
	if head.ID != c.Head.ID || head.Revision != c.Head.Revision || head.RuleSlot() != c.Head.RuleSlot() {
		return preparation.ErrConflict
	}
	return lockCopyDraft(ctx, tx, copydraft.Commit{Target: c.Head.Target, Item: c.Item, Origin: c.Head.Origin})
}
func latestSequence(tx *gorm.DB, slot copydraft.RuleSlot) (int64, error) {
	var seq int64
	if e := slotClause(tx, slot).Where("phase=0").Select("COALESCE(MAX(claim_sequence),0)").Row().Scan(&seq); e != nil || seq < 0 {
		return 0, preparation.ErrUnavailable
	}
	return seq, nil
}
func classifyCommand(tx *gorm.DB, slot copydraft.RuleSlot, row ruleCaptureRow, now time.Time) (copydraft.RuleCaptureState, error) {
	out, e := row.command(slot, now)
	if e != nil || out.State != copydraft.RulePending {
		return out, e
	}
	seq, e := latestSequence(tx, slot)
	if e != nil {
		return copydraft.RuleCaptureState{}, e
	}
	if seq != row.ClaimSequence {
		out.State = copydraft.RuleNotSaved
	}
	return out, nil
}
func pendingCapture(tx *gorm.DB, s copydraft.RuleSlot, now time.Time) (ruleCaptureRow, error) {
	var row ruleCaptureRow
	seq, e := latestSequence(tx, s)
	if e != nil {
		return row, e
	}
	if seq == 0 {
		return row, preparation.ErrNotFound
	}
	err := slotClause(tx, s).Select(ruleMeta).Where(`phase=0 AND claim_sequence=? AND created_at>?
  AND NOT EXISTS (SELECT 1 FROM public.listing_walmart_copy_rule_evidence e
   WHERE e.organization_id=listing_walmart_copy_rule_evidence.organization_id
    AND e.actor_id=listing_walmart_copy_rule_evidence.actor_id AND e.member_id=listing_walmart_copy_rule_evidence.member_id
    AND e.command_key=listing_walmart_copy_rule_evidence.command_key AND e.phase=1)`, seq, now.Add(-copydraft.RuleClaimWindow)).
		Order("claim_sequence DESC").Take(&row).Error
	return row, ruleDBError(err)
}
func insertRuleCapture(tx *gorm.DB, c copydraft.RuleCaptureClaim, now time.Time, sequence int64, state string, evidence *copydraft.CapturedRule) (ruleCaptureRow, error) {
	phase := 1
	if state == copydraft.RulePending {
		phase = 0
	}
	var observed, hash, raw, header, body any
	if evidence != nil {
		observed = evidence.Ref.ObservedAt
		hash = evidence.Ref.Hash
		raw = evidence.RawHash
		b, e := json.Marshal(evidence.Snapshot.Header)
		if e != nil {
			return ruleCaptureRow{}, preparation.ErrUnavailable
		}
		header = string(b)
		body = evidence.Snapshot.Schema
	}
	slot := c.Head.RuleSlot()
	args := append(copyDraftOwnerArgs(slot.Target.Scope), c.Key, phase, sequence, c.ID(), slot.Target.ID(), slot.Lineage, c.Head.ID, c.Head.Revision,
		c.Input.ProductType, c.Input.Version, c.BindingHash, c.Hash(), state, now, observed, hash, raw, header, body)
	wrote := tx.Exec("INSERT INTO "+ruleEvidenceTable+" ("+storage.RuleCaptureColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?::jsonb,?)", args...)
	if wrote.Error != nil || wrote.RowsAffected != 1 {
		return ruleCaptureRow{}, copydraft.ErrUnknown
	}
	return getRuleCommand(tx, slot.Target.Scope, c.Key)
}
func (r *CopyDraftRepository) ClaimRule(ctx context.Context, c copydraft.RuleCaptureClaim) (out copydraft.RuleCaptureState, fresh bool, e error) {
	if r == nil || !r.ruleCapture || ctx == nil || !c.Valid() {
		return out, false, preparation.ErrInvalid
	}
	slot := c.Head.RuleSlot()
	e = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if x := captureLock(tx, slot, c.ID()); x != nil {
			return x
		}
		row, x := getRuleCommand(tx, slot.Target.Scope, c.Key)
		if x == nil {
			if row.InputHash != c.Hash() {
				return preparation.ErrConflict
			}
			if x = c.CheckAccess(ctx); x != nil {
				return x
			}
			now, x := ruleDBTime(tx)
			if x != nil {
				return x
			}
			out, x = classifyCommand(tx, slot, row, now)
			return x
		}
		if !errors.Is(x, preparation.ErrNotFound) {
			return x
		}
		if x = pinRuleCapture(ctx, tx, c); x != nil {
			return x
		}
		if x = c.CheckAccess(ctx); x != nil {
			return x
		}
		now, x := ruleDBTime(tx)
		if x != nil {
			return x
		}
		if _, x = pendingCapture(tx, slot, now); !errors.Is(x, preparation.ErrNotFound) {
			if x == nil {
				return preparation.ErrConflict
			}
			return x
		}
		sequence, x := latestSequence(tx, slot)
		if x != nil || sequence >= copydraft.MaxRevision {
			return preparation.ErrUnavailable
		}
		sequence++
		row, x = insertRuleCapture(tx, c, now, sequence, copydraft.RulePending, nil)
		if x != nil {
			return x
		}
		out, x = classifyCommand(tx, slot, row, now)
		fresh = x == nil
		return x
	})
	if e != nil {
		return copydraft.RuleCaptureState{}, false, e
	}
	return out, fresh, nil
}
func (r *CopyDraftRepository) FinishRule(ctx context.Context, c copydraft.RuleCaptureClaim, v *copydraft.CapturedRule) (out copydraft.RuleCaptureState, e error) {
	if r == nil || !r.ruleCapture || ctx == nil || !c.Valid() ||
		v != nil && (!v.Valid() || v.Ref.ID != c.ID() || v.BindingHash != c.BindingHash || v.Ref.ProductType != c.Input.ProductType || v.Ref.Version != c.Input.Version) {
		return out, preparation.ErrInvalid
	}
	slot := c.Head.RuleSlot()
	e = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if x := captureLock(tx, slot, c.ID()); x != nil {
			return x
		}
		row, x := getRuleCommand(tx, slot.Target.Scope, c.Key)
		if x != nil {
			return x
		}
		if row.InputHash != c.Hash() || row.State != copydraft.RulePending {
			return preparation.ErrConflict
		}
		if x = pinRuleCapture(ctx, tx, c); x != nil {
			return x
		}
		if x = c.CheckAccess(ctx); x != nil {
			return x
		}
		now, x := ruleDBTime(tx)
		if x != nil {
			return x
		}
		if !now.Before(row.CreatedAt.Add(copydraft.RuleClaimWindow)) {
			return preparation.ErrConflict
		}
		state := copydraft.RuleNotSaved
		if v != nil {
			if !v.Ref.Fresh(now) || v.Ref.ObservedAt.Before(row.CreatedAt) {
				return preparation.ErrConflict
			}
			state = copydraft.RuleStored
		}
		newest, x := latestSequence(tx, slot)
		if x != nil {
			return x
		}
		if newest != row.ClaimSequence {
			return preparation.ErrConflict
		}
		saved, x := insertRuleCapture(tx, c, now, row.ClaimSequence, state, v)
		if x != nil {
			return x
		}
		if x = c.CheckAccess(ctx); x != nil {
			return x
		}
		last, x := ruleDBTime(tx)
		if x != nil {
			return x
		}
		if !last.Before(row.CreatedAt.Add(copydraft.RuleClaimWindow)) {
			return preparation.ErrConflict
		}
		out, x = saved.command(slot, last)
		return x
	})
	if e != nil {
		return copydraft.RuleCaptureState{}, e
	}
	return out, nil
}

func (r *CopyDraftRepository) RuleCommand(ctx context.Context, s copydraft.RuleSlot, key string) (out copydraft.RuleCaptureState, e error) {
	if r == nil || !r.ruleCapture || ctx == nil || !s.Valid() || !collection.ValidID(key) {
		return out, preparation.ErrInvalid
	}
	// Serialize with late Finish before declaring an expired claim not saved.
	e = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if x := captureLock(tx, s, ""); x != nil {
			return x
		}
		v, x := getRuleCommand(tx, s.Target.Scope, key)
		if x != nil {
			return x
		}
		now, x := ruleDBTime(tx)
		if x != nil {
			return x
		}
		out, x = classifyCommand(tx, s, v, now)
		return x
	})
	return out, e
}
func (r *CopyDraftRepository) PendingRule(ctx context.Context, s copydraft.RuleSlot) (copydraft.RuleCaptureState, error) {
	if r == nil || !r.ruleCapture || ctx == nil || !s.Valid() {
		return copydraft.RuleCaptureState{}, preparation.ErrInvalid
	}
	tx := r.db.WithContext(ctx)
	now, e := ruleDBTime(tx)
	if e != nil {
		return copydraft.RuleCaptureState{}, e
	}
	row, e := pendingCapture(tx, s, now)
	if e != nil {
		return copydraft.RuleCaptureState{}, e
	}
	return row.command(s, now)
}
func (r *CopyDraftRepository) LatestCapturedRules(ctx context.Context, s copydraft.RuleSlot) ([]copydraft.CapturedRuleRef, error) {
	if r == nil || !r.ruleCapture || ctx == nil || !s.Valid() {
		return nil, preparation.ErrInvalid
	}
	var rows []ruleCaptureRow
	// Lists are metadata only. Scope and product kind are evaluated even when
	// evidence is stale; it must still mask older formal rows for this lineage.
	db := slotClause(r.db.WithContext(ctx), s).Where("state='stored'")
	inner := db.Select("DISTINCT ON (product_type) " + currentRuleMeta).Order("product_type,claim_sequence DESC")
	if e := r.db.WithContext(ctx).Table("(?) AS newest", inner).Order("claim_sequence DESC").Limit(24).Scan(&rows).Error; e != nil {
		return nil, preparation.ErrUnavailable
	}
	out := make([]copydraft.CapturedRuleRef, 0, len(rows))
	for _, v := range rows {
		rr := v.ref()
		if !rr.Rule.Valid() || !copydraft.ValidProof(rr.BindingHash) {
			return nil, preparation.ErrUnavailable
		}
		out = append(out, rr)
	}
	return out, nil
}
func latestCaptureType(tx *gorm.DB, s copydraft.RuleSlot, kind string) (copydraft.CapturedRuleRef, error) {
	var v ruleCaptureRow
	q := slotClause(tx, s).Where("state='stored' AND product_type=?", kind)
	if e := q.Select(currentRuleMeta).Order("claim_sequence DESC").Take(&v).Error; e != nil {
		return copydraft.CapturedRuleRef{}, ruleDBError(e)
	}
	row := v.ref()
	if !row.Rule.Valid() || !copydraft.ValidProof(row.BindingHash) {
		return copydraft.CapturedRuleRef{}, preparation.ErrUnavailable
	}
	return row, nil
}
func (r *CopyDraftRepository) LatestCapturedRuleType(ctx context.Context, s copydraft.RuleSlot, kind string) (copydraft.CapturedRuleRef, error) {
	if r == nil || !r.ruleCapture || ctx == nil || !s.Valid() || len(kind) < 1 || len(kind) > 200 {
		return copydraft.CapturedRuleRef{}, preparation.ErrInvalid
	}
	return latestCaptureType(r.db.WithContext(ctx), s, kind)
}
func (r *CopyDraftRepository) CapturedRule(ctx context.Context, s copydraft.RuleSlot, id string) (copydraft.CapturedRule, error) {
	var out copydraft.CapturedRule
	if r == nil || !r.ruleCapture || ctx == nil || !s.Valid() || !collection.ValidID(id) {
		return out, preparation.ErrInvalid
	}
	var row ruleCaptureRow
	e := slotClause(r.db.WithContext(ctx), s).Select(ruleMeta+",header_json,schema_bytes").Where("record_id=? AND state='stored'", id).Take(&row).Error
	if e != nil {
		return out, ruleDBError(e)
	}
	ref := row.ref()
	out = copydraft.CapturedRule{Ref: ref.Rule, RawHash: row.RawHash, BindingHash: ref.BindingHash,
		Snapshot: walmart.RuleSnapshot{Selection: walmart.RuleSelection{FeedType: walmart.FullFeed, Version: row.SpecVersion, ProductType: row.ProductType},
			Schema: row.SchemaBytes, ObservedAt: row.ObservedAt.UTC()}}
	if len(row.HeaderJSON) > 4096 || json.Unmarshal(row.HeaderJSON, &out.Snapshot.Header) != nil || !out.Valid() {
		return copydraft.CapturedRule{}, preparation.ErrUnavailable
	}
	return out, nil
}

var _ copydraft.RuleCaptureRepository = (*CopyDraftRepository)(nil)
