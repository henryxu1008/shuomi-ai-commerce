package review

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"reflect"
	"time"

	"github.com/google/uuid"
)

type Service struct {
	reader            catalog.VersionedSnapshotReader
	sourceReader      SourcePublicationGateway
	store             Store
	auth              Authorizer
	executionResolver func(context.Context) (CandidateExecutionScope, error)
	executionPolicy   ExecutionPolicyResolver
	executionGate     ExecutionGate
	workbenchAccess   func(context.Context, ExecutionProvenance) error
}

// NewCandidateService composes current candidate intake and human review.
func NewCandidateService(reader catalog.VersionedSnapshotReader, sourceReader SourcePublicationGateway, store Store, auth Authorizer) (*Service, error) {
	if reader == nil || sourceReader == nil || store == nil || auth == nil {
		return nil, ErrUnavailable
	}
	return &Service{reader: reader, sourceReader: sourceReader, store: store, auth: auth}, nil
}
func (s *Service) authorize(ctx context.Context, write, admin bool) (Scope, error) {
	if err := ctx.Err(); err != nil {
		return Scope{}, err
	}
	if s.executionResolver != nil {
		return s.executionScope(ctx, admin)
	}
	i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || !ValidKey(i.UserID) || !ValidKey(i.EffectiveOrganizationID) || i.TenantID != i.EffectiveOrganizationID || !time.Now().Before(i.TokenExpiresAt) {
		return Scope{}, ErrForbidden
	}
	// Scope roles are produced by the existing organization resolver. Configured
	// global user grants cannot substitute for a grant in the effective org.
	a := Scope{i.EffectiveOrganizationID, i.UserID, s.auth.IsTenantAdmin("", i.Roles)}
	allowed, err := authz.AuthorizeOrganization(ctx, s.auth, "", i.EffectiveOrganizationID, i.Roles, authz.PermissionLocalAgentWrite)
	if err != nil {
		return Scope{}, roleReadError(ctx, err)
	}
	if !allowed || admin && !a.Admin {
		return Scope{}, ErrForbidden
	}
	return a, nil
}
func operation(a Scope, key, kind, id string, input any) (Operation, error) {
	if !ValidKey(key) {
		return Operation{}, ErrInvalid
	}
	raw, err := json.Marshal([]any{kind, id, input})
	if err != nil {
		return Operation{}, ErrInvalid
	}
	sum := sha256.Sum256(raw)
	return Operation{a, key, hex.EncodeToString(sum[:])}, nil
}

// CreateFromCandidate admits an already-generated candidate into the existing
// pending review state. It cannot regenerate, approve, Apply or publish it.
func (s *Service) CreateFromCandidate(ctx context.Context, key string, in CandidateInput) (View, error) {
	view, _, err := s.CreateFromCandidateWithTransactionAttempt(ctx, key, in)
	return view, err
}

// TransactionAttempt is true once Store.Run is called, including an ambiguous
// transaction result. Authorization, validation and read-only preflight never
// grant this signal. Callers must not infer a safe retry from a transaction error.
func (s *Service) CreateFromCandidateWithTransactionAttempt(ctx context.Context, key string, in CandidateInput) (View, bool, error) {
	if !in.ContextProvenance.Valid() {
		return View{}, false, ErrInvalid
	}
	if ctx == nil || !ValidKey(in.PublicationID) {
		return View{}, false, ErrInvalid
	}
	if _, err := candidatePolicy(in); err != nil {
		return View{}, false, err
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return View{}, false, ErrInvalid
	}
	if len(raw) > MaxRecordBytes {
		return View{}, false, ErrTooLarge
	}
	var isolated CandidateInput
	if err := json.Unmarshal(raw, &isolated); err != nil {
		return View{}, false, ErrInvalid
	}
	attempted := false
	view, err := withSourceRenewal(ctx, func(ctx context.Context) (View, error) {
		v, ran, e := s.create(ctx, key, isolated.Base, &isolated)
		attempted = attempted || ran
		return v, e
	})
	return view, attempted, err
}

// ValidateCandidate uses the same exact source and fixed field policy as intake,
// without generating or saving a proposal. Intake always repeats this check.
func (s *Service) ValidateCandidate(ctx context.Context, in CandidateInput) (reviewproposal.Proposal, error) {
	if !in.ContextProvenance.Valid() {
		return reviewproposal.Proposal{}, ErrInvalid
	}
	if ctx == nil || !ValidKey(in.PublicationID) {
		return reviewproposal.Proposal{}, ErrInvalid
	}
	if _, err := candidatePolicy(in); err != nil {
		return reviewproposal.Proposal{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	scope, err := s.authorize(ctx, true, false)
	if err != nil {
		return reviewproposal.Proposal{}, err
	}
	if !contentScopeMatches(in, scope) {
		return reviewproposal.Proposal{}, ErrForbidden
	}
	base, source, err := s.source(ctx, s.reader, s.sourceReader, scope, in.Base)
	if err != nil {
		return reviewproposal.Proposal{}, err
	}
	if base.PublicationID != in.PublicationID {
		return reviewproposal.Proposal{}, ErrConflict
	}
	return validateIntakeProposal(ctx, base.Snapshot, source, in)
}

func (s *Service) create(ctx context.Context, key string, in CreateInput, supplied *CandidateInput) (View, bool, error) {
	a, err := s.authorize(ctx, true, false)
	if err != nil {
		return View{}, false, err
	}
	if !ValidKey(in.ProductKey) || in.BaseVersion == 0 || in.BaseVersion > 1<<63-1 {
		return View{}, false, ErrInvalid
	}
	if !contentScopeMatches(*supplied, a) {
		return View{}, false, ErrForbidden
	}
	op, err := operation(a, key, "create_candidate", "", supplied)
	if err != nil {
		return View{}, false, err
	}
	ctx, err = s.sourceReader.AuthorizeRead(ctx)
	if err != nil {
		return View{}, false, mapSourceReadError(err)
	}
	if v, found, e := s.store.Preflight(ctx, op); e != nil || found {
		return v, false, e
	}
	base, source, err := s.source(ctx, s.reader, s.sourceReader, a, in)
	if err != nil {
		return View{}, false, err
	}
	if supplied.PublicationID != base.PublicationID {
		return View{}, false, ErrConflict
	}
	policy, err := candidatePolicy(*supplied)
	if err != nil {
		return View{}, false, err
	}
	proposal, err := validateIntakeProposal(ctx, base.Snapshot, source, *supplied)
	if err != nil {
		return View{}, false, err
	}
	if !proposal.Validation.Valid || policy.Version == "title-review-v1" && (len(proposal.Changes) != 1 || proposal.Changes[0].Field != "title") {
		return View{}, false, ErrInvalid
	}
	if policy.Version == "title-review-v1" {
		if err = ValidateTitle(proposal.Changes[0].Value); err != nil {
			return View{}, false, err
		}
	}
	ctx, err = s.sourceReader.AuthorizeRead(ctx)
	if err != nil {
		return View{}, false, mapSourceReadError(err)
	}
	r := Record{ID: uuid.NewString(), Org: a.Org, Owner: a.Actor, Input: in, BasePublicationID: base.PublicationID, Policy: policy.Version, Before: base.Snapshot.Title, Title: proposal.Changes[0].Value, State: "pending", Revision: 1, Original: proposal}
	if policy.Version == reviewproposal.ContentPolicyVersion {
		r.Before, r.Title = "", ""
		r.Content, err = contentPayload(base.Snapshot, supplied.ContentSelection, proposal)
		if err != nil {
			return View{}, false, err
		}
	}
	r.ContextProvenance = supplied.ContextProvenance.clone()
	if !supplied.Execution.Valid() {
		return View{}, false, ErrInvalid
	}
	if supplied.Execution != nil {
		value := *supplied.Execution
		r.Execution = &value
	}
	if err = r.ValidateStorage(); err != nil {
		return View{}, false, err
	}
	release, err := s.acquireExecutionGate(ctx, r.Execution)
	if err != nil {
		return View{}, false, err
	}
	defer release()
	view, err := s.store.Run(ctx, op, func(tx Tx) (View, error) {
		if v, found, e := tx.Replay(); e != nil || found {
			return v, e
		}
		rechecked, freshSource, e := s.source(ctx, tx.Reader(), tx.SourceReader(), a, in, appliedLookup(tx))
		if e != nil {
			return View{}, e
		}
		if rechecked.Identity != base.Identity || rechecked.Version != base.Version ||
			rechecked.PublicationID != base.PublicationID || !reflect.DeepEqual(rechecked.Snapshot, base.Snapshot) {
			return View{}, ErrConflict
		}
		if _, e = validateIntakeProposal(ctx, rechecked.Snapshot, freshSource, *supplied); e != nil {
			return View{}, e
		}
		// A committed replay above remains a read. Creating a new Agent
		// suggestion needs the original execution's current member/config/mode
		// authority, including in read_only (which may save suggestions).
		if r.Execution != nil {
			if _, e = s.resolveRecordExecutionPolicy(ctx, r); e != nil {
				return View{}, e
			}
		}
		if e := tx.Save(r); e != nil {
			return View{}, e
		}
		v := r.View()
		return v, tx.Complete(v)
	})
	return view, true, err
}
func validID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id && parsed != uuid.Nil
}
func (s *Service) Get(ctx context.Context, id string) (View, error) {
	return withSourceRenewal(ctx, func(ctx context.Context) (View, error) { return s.getOnce(ctx, id) })
}

func (s *Service) getOnce(ctx context.Context, id string) (View, error) {
	a, err := s.authorize(ctx, false, false)
	if err != nil {
		return View{}, err
	}
	if !validID(id) {
		return View{}, ErrInvalid
	}
	if s.sourceReader == nil {
		return View{}, ErrUnavailable
	}
	ctx, err = s.sourceReader.AuthorizeRead(ctx)
	if err != nil {
		return View{}, mapSourceReadError(err)
	}
	r, err := s.store.Read(ctx, a, id)
	if err != nil {
		return View{}, err
	}
	if err := s.authorizeCopy(ctx, r.Execution, r.Restoration); err != nil {
		return View{}, err
	}
	return r.View(), nil
}

// FindAgentReview returns the current Review View for the exact Agent run when
// its review operation exists. It never treats a create-response snapshot as
// the current approval or Apply state.
func (s *Service) FindAgentReview(ctx context.Context, runID string) (View, bool, error) {
	if s == nil || ctx == nil || !ValidKey(runID) {
		return View{}, false, ErrInvalid
	}
	return withLookupRenewal(ctx, func(ctx context.Context) (View, bool, error) { return s.findAgentReviewOnce(ctx, runID) })
}

func (s *Service) findAgentReviewOnce(ctx context.Context, runID string) (View, bool, error) {
	scope, err := s.authorize(ctx, false, false)
	if err != nil {
		return View{}, false, err
	}
	if s.sourceReader == nil {
		return View{}, false, ErrUnavailable
	}
	ctx, err = s.sourceReader.AuthorizeRead(ctx)
	if err != nil {
		return View{}, false, mapSourceReadError(err)
	}
	record, found, err := s.findAgentReview(ctx, scope, runID)
	if err != nil || !found {
		return View{}, found, err
	}
	return record.View(), true, nil
}

// FindAgentTaskReviewState exposes only the current state of this actor's exact
// Agent review to the BusinessTask projection. It grants no Review View,
// decision, or Apply authority to a task reader.
func (s *Service) FindAgentTaskReviewState(ctx context.Context, runID string) (string, bool, error) {
	if s == nil || ctx == nil || !ValidKey(runID) {
		return "", false, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || !ValidKey(identity.UserID) || !ValidKey(identity.EffectiveOrganizationID) ||
		identity.TenantID != identity.EffectiveOrganizationID || !time.Now().Before(identity.TokenExpiresAt) {
		return "", false, ErrForbidden
	}
	allowed, err := authz.AuthorizeOrganization(ctx, s.auth, identity.UserID, identity.EffectiveOrganizationID, identity.Roles, authz.PermissionWorkbenchTaskRead)
	if err != nil {
		return "", false, roleReadError(ctx, err)
	}
	if !allowed {
		return "", false, ErrForbidden
	}
	scope := Scope{Org: identity.EffectiveOrganizationID, Actor: identity.UserID}
	record, found, err := s.findAgentReview(ctx, scope, runID)
	if err != nil || !found {
		return "", found, taskReviewReadError(err)
	}
	return record.State, true, nil
}

func (s *Service) findAgentReview(ctx context.Context, scope Scope, runID string) (Record, bool, error) {
	lookup, ok := s.store.(AgentReviewLookup)
	if !ok {
		return Record{}, false, ErrUnavailable
	}
	id, found, err := lookup.FindAgentReviewID(ctx, scope, runID)
	if err != nil || !found {
		return Record{}, found, err
	}
	record, err := s.store.Read(ctx, scope, id)
	if err != nil || record.Owner != scope.Actor {
		return Record{}, false, ErrUnavailable
	}
	if err := s.authorizeWorkbench(ctx, record.Execution); err != nil {
		return Record{}, false, err
	}
	return record, true, nil
}

// ReadDecisionReceipt and ReadApplyReceipt perform only the authorized,
// serialized lookup. A miss is a point-in-time observation, not cancellation.
func (s *Service) ReadDecisionReceipt(ctx context.Context, key, id string, in DecisionInput) (bool, error) {
	v, err := s.change(ctx, key, id, "decision", in, in.Action != "edit", in.Action != "reject", nil)
	return v.ID == id && err == nil, err
}

func (s *Service) ReadApplyReceipt(ctx context.Context, key, id string, in ApplyInput) (bool, error) {
	v, err := s.change(ctx, key, id, "apply", in, true, true, nil)
	return v.ID == id && err == nil, err
}

func (s *Service) Decide(ctx context.Context, key, id string, in DecisionInput) (View, error) {
	return s.change(ctx, key, id, "decision", in, in.Action != "edit", in.Action != "reject", func(ctx context.Context, tx Tx, r *Record, a Scope) error {
		if err := r.Decide(a.Actor, in); err != nil {
			return err
		}
		if in.Action != "reject" {
			base, err := s.validatePatch(ctx, tx, r, a)
			if err == nil && in.Action == "accept" && r.needsDescriptionRewrite(base.Snapshot.Description) {
				return ErrInvalid
			}
			return err
		}
		return nil
	})
}
func (s *Service) validatePatch(ctx context.Context, tx Tx, r *Record, a Scope) (catalog.PublishedSnapshot, error) {
	if r.Policy == reviewproposal.ContentPolicyVersion {
		base, source, err := s.source(ctx, tx.Reader(), tx.SourceReader(), Scope{Org: a.Org, Actor: r.Owner}, r.Input, appliedLookup(tx))
		if err != nil {
			return base, err
		}
		return base, validateContentPatch(ctx, base, source, *r)
	}
	if err := ValidateTitle(r.Title); err != nil {
		return catalog.PublishedSnapshot{}, err
	}
	base, source, err := s.source(ctx, tx.Reader(), tx.SourceReader(), Scope{Org: a.Org, Actor: r.Owner}, r.Input, appliedLookup(tx))
	if err != nil {
		return base, err
	}
	evidence, err := reviewproposal.CanonicalEvidenceID(source)
	if err != nil {
		return base, err
	}
	if base.PublicationID != r.BasePublicationID || base.Snapshot.Title != r.Before || r.Policy != "title-review-v1" || len(r.Original.Changes) != 1 || r.Original.Changes[0].Field != "title" || len(r.Original.Changes[0].EvidenceIDs) != 1 || r.Original.Changes[0].EvidenceIDs[0] != evidence {
		return base, ErrConflict
	}
	return base, nil
}
func (s *Service) Apply(ctx context.Context, key, id string, in ApplyInput) (View, error) {
	return s.change(ctx, key, id, "apply", in, true, true, func(ctx context.Context, tx Tx, r *Record, a Scope) error {
		if r.State != "accepted" || in.ExpectedRevision != r.Revision || in.ExpectedRevision == 0 {
			return ErrConflict
		}
		base, err := s.validatePatch(ctx, tx, r, a)
		if err != nil {
			return err
		}
		return publishReview(ctx, tx, r, a, base)
	})
}
func (s *Service) change(ctx context.Context, key, id, kind string, input any, admin, sourceRead bool, mutate func(context.Context, Tx, *Record, Scope) error) (View, error) {
	return withSourceRenewal(ctx, func(ctx context.Context) (View, error) {
		v, err := s.changeOnce(ctx, key, id, kind, input, admin, sourceRead, mutate)
		// A rejection needs no source access. Never replay it without the
		// live comparison required for a renewed human authorization.
		if !sourceRead && err == errRecheckAccess {
			return View{}, ErrAccessUnavailable
		}
		return v, err
	})
}

func (s *Service) changeOnce(ctx context.Context, key, id, kind string, input any, admin, sourceRead bool, mutate func(context.Context, Tx, *Record, Scope) error) (View, error) {
	a, err := s.authorize(ctx, true, admin)
	if err != nil {
		return View{}, err
	}
	if !validID(id) {
		return View{}, ErrInvalid
	}
	op, err := operation(a, key, kind, id, input)
	if err != nil {
		return View{}, err
	}
	if sourceRead {
		if s.sourceReader == nil {
			return View{}, ErrUnavailable
		}
		ctx, err = s.sourceReader.AuthorizeRead(ctx)
		if err != nil {
			return View{}, mapSourceReadError(err)
		}
	}
	if v, found, e := s.store.Preflight(ctx, op); e != nil || found {
		if e == nil {
			e = s.authorizeCopy(ctx, v.Execution, v.Restoration)
		}
		if e != nil {
			return View{}, e
		}
		if v.ID != id {
			return View{}, ErrUnavailable
		}
		return v, nil
	}
	if mutate == nil {
		// Never enter the write transaction on a receipt miss. Check current
		// visibility before reporting absence, including restored Chat copy.
		current, err := s.store.Read(ctx, a, id)
		if err != nil {
			return View{}, err
		}
		return View{}, s.authorizeCopy(ctx, current.Execution, current.Restoration)
	}
	gated, release, err := s.changeGate(ctx, a, id)
	if err != nil {
		return View{}, err
	}
	defer release()
	return s.store.Run(ctx, op, func(tx Tx) (View, error) {
		if v, found, e := tx.Replay(); e != nil || found {
			if e == nil {
				e = s.authorizeCopy(ctx, v.Execution, v.Restoration)
			}
			if e != nil {
				return View{}, e
			}
			return v, nil
		}
		r, e := s.loadForChange(ctx, tx, a, id, gated, sourceRead)
		if e != nil {
			return View{}, e
		}
		// Applying a combined proposal also invalidates the pending point it used.
		point := r.Execution != nil && r.Execution.Binding.ContextKind == "own_product" &&
			r.Execution.WorkbenchContextRef.Valid() && r.Execution.SkillVersionRef.Absent() &&
			r.Execution.ContentSelection.SellingPointPosition > 0
		if sourceRead && (r.Restoration != nil || point) {
			if err := checkPointHead(ctx, tx, r.Org, r.Input, r.BasePublicationID); err != nil {
				return View{}, err
			}
		}
		if e = mutate(ctx, tx, &r, a); e != nil {
			return View{}, e
		}
		if e = tx.Save(r); e != nil {
			return View{}, e
		}
		v := r.View()
		return v, tx.Complete(v)
	})
}

// Drafts and formal changes use the same execution gate and authorization
// checks, including the source and every input of a restored proposal.
func (s *Service) changeGate(ctx context.Context, a Scope, id string) (*ExecutionProvenance, func(), error) {
	var gated *ExecutionProvenance
	if s.executionGate != nil {
		before, err := s.store.Read(ctx, a, id)
		if err != nil {
			return nil, nil, err
		}
		if origin := accessExecution(before.Execution, before.Restoration); origin != nil {
			copy := *origin
			gated = &copy
		}
		release, err := s.acquireExecutionGate(ctx, gated)
		if err != nil {
			return nil, nil, err
		}
		return gated, release, nil
	}
	return nil, func() {}, nil
}

func (s *Service) loadForChange(ctx context.Context, tx Tx, a Scope, id string, gated *ExecutionProvenance, sourceRead bool) (Record, error) {
	r, e := tx.Load(id)
	if e != nil {
		return Record{}, e
	}
	if err := s.authorizeCopy(ctx, r.Execution, r.Restoration); err != nil {
		return Record{}, err
	}
	origin, inputs, e := s.restoredOrigin(ctx, tx, r, sourceRead)
	if e != nil {
		return Record{}, e
	}
	if s.executionGate != nil && !sameExecution(gated, origin.Execution) {
		return Record{}, ErrConflict
	}
	if origin.Execution != nil && !origin.Execution.SkillVersionRef.Absent() && s.executionGate == nil {
		return Record{}, ErrUnavailable
	}
	if origin.Execution != nil || s.executionPolicy != nil {
		proof, e := s.resolveRecordExecutionPolicy(ctx, origin)
		if e != nil {
			return Record{}, e
		}
		if e = s.checkCopyPolicies(ctx, proof, inputs); e != nil {
			return Record{}, e
		}
		if proof.Mode == agent.ModeReadOnly {
			return Record{}, ErrForbidden
		}
	}
	return r, nil
}
