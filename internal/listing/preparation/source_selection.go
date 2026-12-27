package preparation

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type CollectionOwnerAuthority interface {
	AuthorizeOwner(context.Context) (collection.AuthorizedOwner, error)
}
type RetainedSourceRepository interface {
	ReadRetainedSource(context.Context, Scope, string) (SourceItem, error)
}
type SourceSelector struct {
	service         *Service
	owners          CollectionOwnerAuthority
	sources         RetainedSourceRepository
	snapshots       catalog.VersionedSnapshotReader
	execution       collection.ExecutionAuthorizer
	executionOwners ExecutionOwnerAuthority
}

type ExecutionOwnerAuthority interface {
	AuthorizeExecutionOwner(context.Context, Scope) (collection.AuthorizedOwner, error)
}

func NewSourceSelector(service *Service, owners CollectionOwnerAuthority, sources RetainedSourceRepository, snapshots catalog.VersionedSnapshotReader) (*SourceSelector, error) {
	if service == nil || owners == nil || sources == nil || snapshots == nil {
		return nil, ErrUnavailable
	}
	return &SourceSelector{service: service, owners: owners, sources: sources, snapshots: snapshots}, nil
}

func (s *SourceSelector) WithExecution(authorization collection.ExecutionAuthorizer, owners ExecutionOwnerAuthority) (*SourceSelector, error) {
	if s == nil || authorization == nil || owners == nil {
		return nil, ErrUnavailable
	}
	s.execution, s.executionOwners = authorization, owners
	return s, nil
}

type AuthorizedSource struct {
	owner    collection.AuthorizedOwner
	source   SourceItem
	snapshot catalog.PublishedSnapshot
}

func (p AuthorizedSource) Read(ctx context.Context) (Scope, SourceItem, catalog.PublishedSnapshot, error) {
	scope, err := p.owner.Scope(ctx)
	if err != nil || p.snapshot.Identity.TenantID != scope.OrganizationID || p.source.Source.ProductKey != p.snapshot.Identity.ProductKey || p.source.Source.PublicationID != p.snapshot.PublicationID || p.source.Source.Version != p.snapshot.Version {
		return Scope{}, SourceItem{}, catalog.PublishedSnapshot{}, ErrForbidden
	}
	copy := p.snapshot
	copy.Snapshot, err = catalog.CloneProductSnapshot(copy.Snapshot)
	if err != nil {
		return Scope{}, SourceItem{}, catalog.PublishedSnapshot{}, ErrUnavailable
	}
	return scope, p.source, copy, nil
}

// The durable preparation source, including its original Catalog version,
// remains readable after mutable collection membership moves or is archived.
// Both current Supply read and Data read are still required for the old owner.
func (s *SourceSelector) Select(ctx context.Context, id string) (AuthorizedSource, error) {
	if s == nil || ctx == nil {
		return AuthorizedSource{}, ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	scope, err := s.service.authorize(ctx, PermissionRead)
	if err != nil {
		return AuthorizedSource{}, err
	}
	if !collection.ValidID(id) {
		return AuthorizedSource{}, ErrInvalid
	}
	owner, err := s.dataOwner(ctx, scope)
	if err != nil {
		return AuthorizedSource{}, err
	}
	return s.readSelected(ctx, scope, owner, id)
}

func (s *SourceSelector) SelectForExecution(ctx context.Context, scope Scope, id string) (AuthorizedSource, error) {
	if s == nil || ctx == nil || s.execution == nil || s.executionOwners == nil || scope.Validate() != nil {
		return AuthorizedSource{}, ErrForbidden
	}
	if !collection.ValidID(id) {
		return AuthorizedSource{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	if err := s.execution.AuthorizeExecution(ctx, scope, PermissionRead); err != nil {
		return AuthorizedSource{}, ErrForbidden
	}
	owner, err := s.executionOwners.AuthorizeExecutionOwner(ctx, scope)
	if err != nil {
		return AuthorizedSource{}, err
	}
	current, err := owner.Scope(ctx)
	if err != nil || current != scope {
		return AuthorizedSource{}, ErrForbidden
	}
	source, err := s.readSelected(ctx, scope, owner, id)
	if err != nil {
		return AuthorizedSource{}, err
	}
	if collection.IsResearchFixtureProduct(source.source.Source.ProductKey) {
		return AuthorizedSource{}, ErrForbidden
	}
	return source, nil
}

func (s *SourceSelector) dataOwner(ctx context.Context, scope Scope) (collection.AuthorizedOwner, error) {
	owner, err := s.owners.AuthorizeOwner(ctx)
	if err != nil {
		return collection.AuthorizedOwner{}, err
	}
	if current, err := owner.Scope(ctx); err != nil || current != scope {
		return collection.AuthorizedOwner{}, ErrForbidden
	}
	return owner, nil
}

func validRetainedSource(source SourceItem) bool {
	return collection.ValidID(source.ID) && collection.ValidID(source.PreparationID) && collection.ValidID(source.CollectionItemID) && source.CollectionRevision > 0 && authidentity.IsBoundedIdentifier(source.Source.ProductKey) && authidentity.IsBoundedIdentifier(source.Source.PublicationID) && source.Source.Version > 0 && source.Source.Version <= 1<<63-1
}

type retainedPageReader interface {
	ReadRetainedPage(context.Context, Scope, string, []string) ([]SourceItem, error)
}

// VisitPage provides the same actor-private retained versions as Select. Only
// the current page is read. A missing snapshot leaves its row unavailable. A
// changed owner, preparation or publication invalidates the complete result.
func (s *SourceSelector) VisitPage(ctx context.Context, scope Scope, prepID string, ids []string, visit func(SourceItem, catalog.PublishedSnapshot)) error {
	if s == nil || ctx == nil || scope.Validate() != nil || !collection.ValidID(prepID) || len(ids) > 100 || visit == nil {
		return ErrInvalid
	}
	reader, ok := s.sources.(retainedPageReader)
	snapshots, canVisit := s.snapshots.(catalog.SnapshotPageReader)
	if !ok || !canVisit {
		return ErrUnavailable
	}
	current, err := s.service.authorize(ctx, PermissionRead)
	if err != nil || current != scope {
		return ErrForbidden
	}
	owner, err := s.dataOwner(ctx, scope)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	expected := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !collection.ValidID(id) || expected[id] {
			return ErrInvalid
		}
		expected[id] = true
	}
	items, err := reader.ReadRetainedPage(ctx, scope, prepID, ids)
	if err != nil {
		return err
	}
	if len(items) != len(ids) {
		return ErrForbidden
	}
	for _, item := range items {
		if !expected[item.ID] || item.PreparationID != prepID || !validRetainedSource(item) {
			return ErrForbidden
		}
		delete(expected, item.ID)
	}
	return s.visitRetained(ctx, scope, owner, snapshots, items, visit)
}

func (s *SourceSelector) visitRetained(ctx context.Context, scope Scope, owner collection.AuthorizedOwner, snapshots catalog.SnapshotPageReader, items []SourceItem, visit func(SourceItem, catalog.PublishedSnapshot)) error {
	sources := make(map[catalog.SnapshotVersion][]SourceItem)
	refs := make([]catalog.SnapshotVersion, 0, len(items))
	for _, item := range items {
		ref := catalog.SnapshotVersion{ProductKey: item.Source.ProductKey, Version: item.Source.Version}
		if len(sources[ref]) == 0 {
			refs = append(refs, ref)
		}
		sources[ref] = append(sources[ref], item)
	}
	err := snapshots.VisitSnapshots(ctx, scope.OrganizationID, refs, func(snapshot catalog.PublishedSnapshot) error {
		ref := catalog.SnapshotVersion{ProductKey: snapshot.Identity.ProductKey, Version: snapshot.Version}
		if len(sources[ref]) == 0 {
			return ErrForbidden
		}
		for _, source := range sources[ref] {
			proof := AuthorizedSource{owner: owner, source: source, snapshot: snapshot}
			authorized, item, product, err := proof.Read(ctx)
			if err != nil || authorized != scope {
				return ErrForbidden
			}
			visit(item, product)
		}
		delete(sources, ref)
		return nil
	})
	if err != nil {
		return err
	}
	_, err = s.dataOwner(ctx, scope)
	return err
}

func (s *SourceSelector) readSelected(ctx context.Context, scope Scope, owner collection.AuthorizedOwner, id string) (AuthorizedSource, error) {
	source, err := s.sources.ReadRetainedSource(ctx, scope, id)
	if err != nil {
		return AuthorizedSource{}, err
	}
	if source.ID != id || !validRetainedSource(source) {
		return AuthorizedSource{}, ErrUnavailable
	}
	snapshot, err := s.snapshots.GetSnapshot(ctx, catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: source.Source.ProductKey}, source.Source.Version)
	if err != nil {
		return AuthorizedSource{}, ErrUnavailable
	}
	proof := AuthorizedSource{owner: owner, source: source, snapshot: snapshot}
	if _, _, _, err = proof.Read(ctx); err != nil {
		return AuthorizedSource{}, err
	}
	return proof, nil
}
