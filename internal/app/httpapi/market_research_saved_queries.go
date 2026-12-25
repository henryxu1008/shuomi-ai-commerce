package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/dataacquisition"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
)

// This existing owner adapter only exposes terminal-query metadata with a
// witness of one exact still-readable original in its original active batch.
// Neither this path nor the provenance reader admits or resumes acquisition.
func (a researchSources) ReadSavedQueries(ctx context.Context, scope collection.Scope) (goalread.SavedQueryInventory, error) {
	out := goalread.SavedQueryInventory{Queries: []goalread.SavedQuery{}}
	if a.data == nil || a.collections == nil {
		return out, research.ErrUnavailable
	}
	jobs, incomplete, err := a.data.SavedResearchJobs(ctx, scope)
	if err != nil {
		return out, researchProvenanceFailure(err)
	}
	out.Incomplete = incomplete
	// Bound both query and witness reads. A query in the history with no
	// verifiable current original is not presented as an available sample.
	for index, job := range jobs {
		if index == goalread.MaxSavedQueries {
			out.Incomplete = true
			break
		}
		label := job.Query.Keyword
		if job.Query.Mode == "category" {
			label = job.Query.CategoryNode
		}
		if !goalread.CanDisplaySavedQueryLabel(label) {
			out.Incomplete = true
			continue
		}
		batch, e := a.collections.ReadBatch(ctx, job.BatchID)
		if errors.Is(e, collection.ErrForbidden) {
			return out, research.ErrForbidden
		}
		if e != nil || batch.ID != job.BatchID || batch.ArchivedAt != nil || batch.Count == 0 || batch.Revision < 1 {
			out.Incomplete = true
			continue
		}
		page, e := a.collections.ListItems(ctx, batch.ID, collection.Query{Limit: 3})
		if errors.Is(e, collection.ErrForbidden) {
			return out, research.ErrForbidden
		}
		if e != nil {
			out.Incomplete = true
			continue
		}
		queryDigest := collection.Digest(job.Query)
		witness := ""
		for _, item := range page.Items {
			if item.BatchID != batch.ID || item.ArchivedAt != nil || item.Source.Kind != "amazon_data" || collection.IsResearchFixtureProduct(item.Source.ProductKey) {
				continue
			}
			original, e := a.data.Provenance(ctx, dataacquisition.Principal{Scope: scope}, item.Source)
			if errors.Is(e, dataacquisition.ErrForbidden) {
				return out, research.ErrForbidden
			}
			if e != nil || original.JobID != job.ID || original.Source != item.Source || collection.Digest(original.Query) != queryDigest {
				continue
			}
			current, e := a.collections.ReadResearchEvidenceItem(ctx, scope, collection.SelectionInput{ItemID: item.ID, ExpectedRevision: item.Revision, OriginalPublicationID: item.Source.PublicationID, OriginalVersion: item.Source.Version}, &item.Source)
			if errors.Is(e, collection.ErrForbidden) {
				return out, research.ErrForbidden
			}
			if e != nil || current.BatchID != batch.ID {
				continue
			}
			// No original product content is retained here.
			witness = collection.Digest(struct {
				ItemID   string
				Revision int64
				Source   collection.Source
				Checksum string
			}{item.ID, item.Revision, item.Source, original.Checksum})
			break
		}
		if witness == "" {
			out.Incomplete = true
			continue
		}
		end, e := a.collections.ReadBatch(ctx, batch.ID)
		if errors.Is(e, collection.ErrForbidden) {
			return out, research.ErrForbidden
		}
		if e != nil || end.ID != batch.ID || end.Revision != batch.Revision || end.ArchivedAt != nil {
			out.Incomplete = true
			continue
		}
		out.Queries = append(out.Queries, goalread.SavedQuery{JobID: job.ID, BatchID: batch.ID, BatchRevision: batch.Revision,
			QueryDigest: queryDigest, WitnessDigest: witness, Site: job.Query.Site, Mode: job.Query.Mode, Label: label, CategoryNode: job.Query.CategoryNode,
			CreatedAt: job.CreatedAt.UTC().Format(time.RFC3339Nano), State: job.State, Limit: job.Query.Limit, Saved: job.Saved, Failed: job.Failed})
	}
	return out, ctx.Err()
}
