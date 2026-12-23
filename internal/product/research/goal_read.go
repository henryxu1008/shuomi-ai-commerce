package research

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// GoalEvidence is a readback of one reference previously emitted by List, not
// an alternative single-item analysis endpoint. No additional facts are exposed.
type GoalEvidence struct {
	Title, SourceKind            string
	Current, AssessmentAvailable bool
}

// ReadGoalEvidence checks the surviving original link inside the original
// candidate. Do not substitute the selected link, a newer publication, or a
// different member. Archived projects are never exposed by a Chat reopen.
func (s *Service) ReadGoalEvidence(ctx context.Context, scope collection.Scope, project string, c AnalysisChoice) (GoalEvidence, error) {
	if err := s.AuthorizeAnalysisProject(ctx, scope, project, true); err != nil {
		return GoalEvidence{}, err
	}
	if !collection.ValidID(c.CandidateID) || !collection.ValidID(c.LinkID) || c.ExpectedRevision < 1 || len(c.EvidenceDigest) != 64 || !ValidSelection(c.Selection) {
		return GoalEvidence{}, ErrInvalid
	}
	if !s.manualEvidenceAllowed(scope, project, c.CandidateID, c.LinkID, c.Selection) {
		return GoalEvidence{}, ErrNotFound
	}
	load := func() (AnalysisEvidence, error) {
		return s.Store.ReadAnalysisEvidence(ctx, scope, project, c.CandidateID, c.LinkID)
	}
	evidence, err := load()
	if err != nil {
		return GoalEvidence{}, err
	}
	if evidence.Ref == nil {
		return GoalEvidence{}, ErrNotFound
	}
	if evidence.CandidateRevision < c.ExpectedRevision || evidence.CandidateRevision == c.ExpectedRevision && evidence.SelectedLinkID != c.LinkID {
		return GoalEvidence{}, ErrConflict
	}
	ref := *evidence.Ref
	if ref.Digest() != c.EvidenceDigest || ref.Selection != c.Selection {
		return GoalEvidence{}, ErrConflict
	}
	ob, err := s.Sources.Observe(ctx, scope, project, ref.Selection)
	if err != nil {
		return GoalEvidence{}, err
	}
	if !ValidObservation(ob, ref.Selection) || ob.Ref != ref {
		return GoalEvidence{}, ErrConflict
	}
	end, err := load()
	if err != nil {
		return GoalEvidence{}, err
	}
	if end.Ref == nil || *end.Ref != ref || end.SelectedLinkID != evidence.SelectedLinkID || end.CandidateRevision != evidence.CandidateRevision {
		return GoalEvidence{}, ErrConflict
	}
	if err = s.AuthorizeAnalysisProject(ctx, scope, project, true); err != nil {
		return GoalEvidence{}, err
	}
	identity := ob.Identity()
	return GoalEvidence{Title: ob.Title, SourceKind: ref.Source.Kind, Current: end.CandidateRevision == c.ExpectedRevision && end.SelectedLinkID == c.LinkID, AssessmentAvailable: s.AssessmentsEnabled() && identity.Platform == "amazon" && identity.Market == "us"}, nil
}
