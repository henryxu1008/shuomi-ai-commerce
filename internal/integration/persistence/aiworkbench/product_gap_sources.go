package aiworkbenchpersistence

import (
	"context"
	"database/sql"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

// ProductGapSource is an existing proposal which can still be confirmed, or
// its already-confirmed task. It is not a grant or an additional work queue.
type ProductGapSource struct {
	Proposal aiworkbench.ExecutionProposal
	Task     *aiworkbench.BusinessTask
}

// Unlike the chat page's latest proposal card, this read must cover every
// candidate for this exact item/publication, even when the user has paged away.
func (s *Store) ProductGapSources(ctx context.Context, scope aiworkbench.Scope, conversation string, subject aiworkbench.Subject) ([]ProductGapSource, error) {
	if !validScope(scope) || !validKey(conversation) || subject.Kind != "own_product" || !validKey(subject.ID) || subject.CatalogVersion == "" || subject.PublicationID == "" {
		return nil, aiworkbench.ErrInvalid
	}
	var result []ProductGapSource
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []proposalRow
		err := tx.Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND context_kind=? AND operation_id=? AND catalog_version=? AND publication_id=? AND kind=?",
			scope.OrganizationID, scope.ActorID, conversation, subject.Kind, subject.ID, subject.CatalogVersion, subject.PublicationID, aiworkbench.ContentTaskKind).Find(&rows).Error
		if err != nil {
			return unavailable(err)
		}
		for _, row := range rows {
			if row.Digest != proposalDigest(row) {
				return aiworkbench.ErrUnavailable
			}
			task, found, err := s.lookupProposalTask(tx, scope, conversation, row.ID)
			if err != nil {
				return err
			}
			source := ProductGapSource{Proposal: proposal(row)}
			if found {
				source.Task = &task
			} else {
				// The original Confirm gate, not time, decides whether an
				// unconfirmed proposal superseded by another turn can still run.
				current, err := isCurrentProposalSource(tx, scope, row)
				if err != nil {
					return err
				}
				if !current {
					continue
				}
			}
			result = append(result, source)
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return result, err
}
