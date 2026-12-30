package reviewpersistence

import (
	_ "embed"
	"encoding/json"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"gorm.io/gorm"
)

//go:embed draft.sql
var draftSQL string

// InstallDraftSchema is an explicit owner operation, separate from the
// six-table Review contract and never invoked by a request.
func InstallDraftSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return review.ErrUnavailable
	}
	return db.Exec(draftSQL).Error
}

// Even an organization administrator only has their own private editor.
// The enclosing transaction already holds FOR UPDATE on the proposal.
func (t *transaction) privateDraft(id, member string) *gorm.DB {
	return t.db.Table("product_review_drafts").Where("org=? AND actor=? AND member_id=? AND proposal_id=?", t.op.Scope.Org, t.op.Scope.Actor, member, id)
}

func (t *transaction) LoadDraft(id, member string) (review.StoredDraft, error) {
	var row struct {
		DraftVersion uint64
		MutationID   string
		Payload      []byte
	}
	err := t.privateDraft(id, member).Select("draft_version,mutation_id,CASE WHEN octet_length(payload) <= ? THEN payload END AS payload", review.MaxDraftBytes).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return review.StoredDraft{}, nil
	}
	var d review.StoredDraft
	if err != nil || row.DraftVersion == 0 || json.Unmarshal(row.Payload, &d) != nil {
		return review.StoredDraft{}, review.ErrUnavailable
	}
	d.Version, d.MutationID = row.DraftVersion, row.MutationID
	return d, nil
}

func (t *transaction) SaveDraft(id, member string, next review.StoredDraft) error {
	raw, err := json.Marshal(next)
	if err != nil {
		return review.ErrInvalid
	}
	if len(raw) > review.MaxDraftBytes {
		return review.ErrTooLarge
	}
	var q *gorm.DB
	if next.Version == 1 {
		q = t.db.Exec("INSERT INTO product_review_drafts (org,actor,member_id,proposal_id,draft_version,mutation_id,payload) VALUES (?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", t.op.Scope.Org, t.op.Scope.Actor, member, id, next.Version, next.MutationID, raw)
	} else {
		q = t.privateDraft(id, member).Where("draft_version=?", next.Version-1).Updates(map[string]any{"draft_version": next.Version, "mutation_id": next.MutationID, "payload": raw})
	}
	if q.Error != nil {
		return review.ErrUnavailable
	}
	if q.RowsAffected != 1 {
		return review.ErrConflict
	}
	return nil
}
