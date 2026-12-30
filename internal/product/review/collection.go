package review

import (
	"context"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

const MaxPageSize = 100

type PageCursor struct {
	ID string
}

type PageRequest struct {
	Limit  int
	Cursor *PageCursor
}

func (r PageRequest) Validate() error {
	if r.Limit < 1 || r.Limit > MaxPageSize {
		return ErrInvalid
	}
	if r.Cursor != nil && !validID(r.Cursor.ID) {
		return ErrInvalid
	}
	return nil
}

type CollectionItem struct {
	restoration      *Restoration
	Restoration      bool
	Execution        *ExecutionProvenance
	ContentSelection reviewproposal.ContentSelection
	ID               string
	ProductKey       string
	BaseVersion      uint64
	Revision         uint64
	State            string
}

type Page struct {
	Items      []CollectionItem
	NextCursor *PageCursor
}

func (s *Service) List(ctx context.Context, request PageRequest) (Page, error) {
	return withSourceRenewal(ctx, func(ctx context.Context) (Page, error) { return s.listOnce(ctx, request) })
}

func (s *Service) listOnce(ctx context.Context, request PageRequest) (Page, error) {
	scope, err := s.authorize(ctx, false, false)
	if err != nil {
		return Page{}, err
	}
	if err := request.Validate(); err != nil {
		return Page{}, err
	}
	if s.sourceReader == nil {
		return Page{}, ErrUnavailable
	}
	ctx, err = s.sourceReader.AuthorizeRead(ctx)
	if err != nil {
		return Page{}, mapSourceReadError(err)
	}
	page, err := s.store.List(ctx, scope, request)
	if err != nil {
		return Page{}, err
	}
	if request.Cursor != nil {
		anchor, e := s.store.Read(ctx, scope, request.Cursor.ID)
		if e != nil {
			if e == ErrNotFound {
				return Page{}, ErrInvalid
			}
			return Page{}, e
		}
		if e = s.authorizeCopy(ctx, anchor.Execution, anchor.Restoration); e != nil {
			if e == ErrNotFound || e == ErrForbidden {
				return Page{}, ErrInvalid
			}
			return Page{}, e
		}
	}
	kept := page.Items[:0]
	for _, item := range page.Items {
		if e := s.authorizeCopy(ctx, item.Execution, item.restoration); e != nil {
			if e != ErrForbidden && e != ErrNotFound {
				return Page{}, e
			}
			continue
		}
		kept = append(kept, item)
	}
	if len(kept) == 0 && len(page.Items) != 0 {
		return Page{}, ErrUnavailable
	}
	if len(kept) != len(page.Items) && page.NextCursor != nil {
		if len(kept) == 0 {
			return Page{}, ErrUnavailable
		}
		page.NextCursor = &PageCursor{ID: kept[len(kept)-1].ID}
	}
	page.Items = kept
	return page, nil
}

// CollectionItemForPersistence projects a validated bounded persistence row.
func CollectionItemForPersistence(record Record) (CollectionItem, error) {
	if err := ValidateStoredRecord(record); err != nil {
		return CollectionItem{}, err
	}
	if record.State != "pending" && record.State != "accepted" {
		return CollectionItem{}, ErrUnavailable
	}
	item := CollectionItem{restoration: record.Restoration, Restoration: record.Restoration != nil, ID: record.ID, Execution: accessExecution(record.Execution, record.Restoration), ProductKey: record.Input.ProductKey, BaseVersion: record.Input.BaseVersion, Revision: record.Revision, State: record.State}
	if record.Content != nil {
		item.ContentSelection = record.Content.Selection
	}
	if err := ValidateCollectionItem(item); err != nil {
		return CollectionItem{}, err
	}
	return item, nil
}

func ValidateCollectionItem(item CollectionItem) error {
	if item.Restoration && (item.restoration == nil || item.Execution == nil || *item.Execution != item.restoration.Origin || !item.ContentSelection.Valid() || item.ContentSelection.SEOKeywords) {
		return ErrUnavailable
	}
	if !item.ContentSelection.Absent() && !item.ContentSelection.Valid() {
		return ErrUnavailable
	}
	if !validID(item.ID) || !ValidKey(item.ProductKey) || item.BaseVersion == 0 || item.BaseVersion > 1<<63-1 || item.Revision == 0 || item.Revision > 1<<63-1 || (item.State != "pending" && item.State != "accepted") {
		return ErrUnavailable
	}
	return nil
}
