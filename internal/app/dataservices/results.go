package dataservicesapp

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"

	sourcestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/dataacquisition"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

type capturedResultReader struct{ store sourcing.PublicationReadStore }

// SavedResearchJob is only the original terminal-query metadata. In
// particular it carries neither the credential, funding, price nor command.
type SavedResearchJob struct {
	ID, BatchID, State string
	Query              dataacquisition.Query
	Saved, Failed      int
	CreatedAt          time.Time
}

// SavedResearchJobs always uses the pure repository read even if execution is
// enabled. Service.Read/Results would EnsureExecution for a pending job.
func (m *Module) SavedResearchJobs(ctx context.Context, scope collection.Scope) ([]SavedResearchJob, bool, error) {
	const limit = 20
	if m == nil || scope.Validate() != nil {
		return nil, false, dataacquisition.ErrForbidden
	}
	p := dataacquisition.Principal{Scope: scope}
	current, err := m.access.Resolve(ctx, collection.PermissionRead)
	if err != nil || current != scope {
		return nil, false, dataacquisition.ErrForbidden
	}
	if err = m.live.CheckRead(ctx, p); err != nil {
		return nil, false, err
	}
	jobs, err := m.repo.List(ctx, scope, limit)
	if err != nil {
		return nil, false, err
	}
	out := make([]SavedResearchJob, 0, len(jobs))
	for _, j := range jobs {
		// The existing history list is actor-scoped. This new consumer also
		// requires the original exact current member and an already saved
		// terminal US keyword/category query (never a synthetic fixture).
		if j.Scope != scope || !j.Discovered || j.Pending != 0 || j.Saved < 1 || !collection.ValidID(j.ID) || !collection.ValidID(j.BatchID) ||
			j.Query.Site != "us" || (j.Query.Mode != "keyword" && j.Query.Mode != "category") ||
			(j.State != "SUCCEEDED" && j.State != "PARTIAL" && j.State != "CANCELED") {
			continue
		}
		out = append(out, SavedResearchJob{ID: j.ID, BatchID: j.BatchID, State: j.State, Query: j.Query, Saved: j.Saved, Failed: j.Failed, CreatedAt: j.CreatedAt})
	}
	if err = m.live.CheckRead(ctx, p); err != nil {
		return nil, false, err
	}
	return out, len(jobs) == limit, nil
}

func (m *Module) Provenance(ctx context.Context, p dataacquisition.Principal, source collection.Source) (dataacquisition.Provenance, error) {
	return m.reader.Provenance(ctx, p, source, m.results)
}

// UsageProduct derives display text for one original saved console-visible
// Amazon result. It keeps the result's requested-field projection.
func (m *Module) UsageProduct(ctx context.Context, organization, itemID string) (string, error) {
	scope, err := m.access.Resolve(ctx, collection.PermissionRead)
	if err != nil || scope.OrganizationID != organization || !collection.ValidID(itemID) {
		return "", dataacquisition.ErrNotFound
	}
	job, item, err := m.repo.ReadCaptured(ctx, scope, itemID)
	if err != nil {
		return "", err
	}
	if job.Scope != scope || !collection.ValidID(job.ID) || item.ID != itemID || item.State != "SAVED" ||
		item.Source == nil || item.Source.OperationID != itemID || item.Source.PublicationID != itemID ||
		item.Evidence == nil || item.ASIN != item.Evidence.ASIN {
		return "", dataacquisition.ErrNotFound
	}
	if err = m.results.Verify(ctx, scope, *item.Source, *item.Evidence); err != nil {
		return "", err
	}
	if err = m.live.CheckRead(ctx, dataacquisition.Principal{Scope: scope}); err != nil {
		return "", err
	}
	for _, field := range job.Query.Fields {
		if field == "title" {
			return item.Evidence.Title, nil
		}
	}
	for _, field := range job.Query.Fields {
		if field == "asin" {
			return item.Evidence.ASIN, nil
		}
	}
	return "", dataacquisition.ErrNotFound
}

func transactionResultReader(tx *gorm.DB) (dataacquisition.CapturedResultReader, error) {
	reader, err := sourcestore.NewTransactionReader(tx, newCatalogBridge)
	if err != nil {
		return nil, err
	}
	return capturedResultReader{reader}, nil
}

func (r capturedResultReader) Verify(ctx context.Context, scope collection.Scope, source collection.Source, evidence dataacquisition.Evidence) error {
	if scope.Validate() != nil || source.Kind != "amazon_data" || source.PublicationID != source.OperationID || !collection.ValidID(source.PublicationID) || evidence.Validate() != nil {
		return dataacquisition.ErrInvalid
	}
	p, err := r.store.Read(ctx, scope.OrganizationID, source.PublicationID)
	if err != nil {
		return dataacquisition.ErrUnavailable
	}
	raw, err := json.Marshal(evidence)
	if err != nil {
		return dataacquisition.ErrUnavailable
	}
	if p.Receipt.ActorID != scope.ActorID || p.Receipt.OrganizationID != scope.OrganizationID || p.Receipt.ProductKey != source.ProductKey || p.Receipt.PublicationID != source.PublicationID || p.Receipt.CatalogVersion != source.Version || p.Receipt.Producer.Kind != "amazon_data" || p.Envelope.RawReference.Checksum != sourcing.RawSnapshotChecksum(string(raw)) {
		return dataacquisition.ErrUnavailable
	}
	return nil
}
