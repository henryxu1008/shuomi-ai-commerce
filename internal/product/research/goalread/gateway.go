package goalread

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/invopop/jsonschema"
	strict "sigs.k8s.io/json"
)

type request struct {
	Conversation        string   `json:"conversation"`
	Message             string   `json:"message"`
	Member              string   `json:"member"`
	BoundProject        string   `json:"boundProject,omitempty"`
	Parent              string   `json:"parent,omitempty"`
	Refs                []string `json:"refs,omitempty"`
	PriorDigest         string   `json:"priorDigest,omitempty"`
	Project             string   `json:"project,omitempty"`
	After               string   `json:"after,omitempty"`
	Pins                []pin    `json:"pins,omitempty"`
	IncludeSavedQueries bool     `json:"includeSavedQueries,omitempty"`
}
type Gateway struct {
	projects     ProjectReader
	research     ResearchReader
	inspector    Inspector
	bound        *commercetool.BoundToolSet
	deps         commercetool.InvocationDependencies
	savedQueries SavedQueryReader
}

func Definitions() []commercetool.Definition {
	reflector := jsonschema.Reflector{Anonymous: true, ExpandedStruct: true}
	in, _ := json.Marshal(reflector.Reflect(request{}))
	out, _ := json.Marshal(reflector.Reflect(output{}))
	var ds []commercetool.Definition
	for _, r := range []commercetool.ToolRef{DiscoverRef(), SamplesRef(), InspectRef(), AssessmentRef()} {
		permission := pc.PermissionRead
		desc := "Discover eligible active private research projects; only a unique complete result can supply the project."
		switch r {
		case SamplesRef():
			desc = "Read one page of saved research samples from a prior project row, or its next sample page."
		case InspectRef():
			permission = authz.PermissionLocalAgentWrite
			desc = "Inspect exact saved facts of two to five prior comparable sample rows; not market-wide demand."
		case AssessmentRef():
			desc = "Read only exact pre-existing assessment records for one prior inspected sample with assessmentAvailable=true. Historical costs cannot support a current conclusion."
		}
		ds = append(ds, commercetool.Definition{Ref: r, Owner: "product.research", Capability: "product.research", Description: desc, InputSchema: in, OutputSchema: out, Risk: commercetool.RiskRead, Permission: commercetool.PermissionRequirement{Permission: permission}, SideEffects: commercetool.SideEffectPolicy{Mode: commercetool.SideEffectNone}, Idempotency: commercetool.IdempotencyPolicy{Mode: commercetool.IdempotencyDeterministic}, Timeout: commercetool.TimeoutPolicy{Duration: 15 * time.Second}, Retry: commercetool.RetryPolicy{Owner: commercetool.RetryOwnerNone}, Usage: commercetool.UsagePolicy{Owner: commercetool.UsageOwnerUnmetered}})
	}
	return ds
}

// BoundDefinitions returns only the tools admitted by this gateway’s registry.
func (g *Gateway) BoundDefinitions() []commercetool.Definition { return g.bound.Definitions() }

func New(p ProjectReader, r ResearchReader, i Inspector, def commercetool.AgentDefinition, deps commercetool.InvocationDependencies, saved ...SavedQueryReader) (*Gateway, error) {
	if p == nil || r == nil || i == nil || len(saved) > 1 {
		return nil, agent.ErrUnavailable
	}
	g := &Gateway{projects: p, research: r, inspector: i, deps: deps}
	if len(saved) == 1 {
		g.savedQueries = saved[0]
	}
	var ts []commercetool.Tool
	for _, d := range Definitions() {
		ts = append(ts, commercetool.Tool{Definition: d, Executor: g})
	}
	reg, e := commercetool.NewRegistry(ts...)
	if e != nil {
		return nil, e
	}
	g.bound, e = reg.Bind(def, deps)
	if e != nil {
		return nil, e
	}
	return g, nil
}
func verifyPrincipal(ctx context.Context, b agent.Binding, p commercetool.Principal) (collection.Scope, error) {
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	s := collection.Scope{OrganizationID: id.TenantID, ActorID: id.UserID, MemberID: id.EffectiveMemberID}
	if !ok || !b.Valid() || b.ContextKind != agent.MessageGoalContextKind || s.Validate() != nil || s.OrganizationID != p.TenantID || s.ActorID != p.UserID || s.MemberID != b.MessageGoal.MemberID {
		return collection.Scope{}, research.ErrForbidden
	}
	return s, nil
}
func input(b agent.Binding) request {
	return request{Conversation: b.MessageGoal.ConversationID, Message: b.ContextID, Member: b.MessageGoal.MemberID, BoundProject: b.MessageGoal.ProjectID}
}
func (g *Gateway) Invoke(ctx context.Context, ref commercetool.ToolRef, m commercetool.CallMetadata, b agent.Binding) (commercetool.Result, error) {
	if !b.Valid() || b.ContextKind != agent.MessageGoalContextKind || ref != DiscoverRef() {
		return commercetool.Result{}, guard(agent.ErrInvalid)
	}
	return g.invoke(ctx, ref, m, input(b))
}

// InvokeLocalDiscovery extends only the server-selected native local read.
// The model still selects the original root tool without parameters.
func (g *Gateway) InvokeLocalDiscovery(ctx context.Context, ref commercetool.ToolRef, m commercetool.CallMetadata, b agent.Binding) (commercetool.Result, error) {
	if !b.Valid() || b.ContextKind != agent.MessageGoalContextKind || ref != DiscoverRef() {
		return commercetool.Result{}, guard(agent.ErrInvalid)
	}
	q := input(b)
	q.IncludeSavedQueries = g.savedQueries != nil && b.MessageGoal.ProjectID == ""
	return g.invoke(ctx, ref, m, q)
}
func resolve(ref commercetool.ToolRef, b agent.Binding, s collection.Scope, obs agent.Observation, in agent.ObservationInput) (request, error) {
	q := input(b)
	o, e := parse(obs)
	if e != nil || in.CallID != obs.CallID || !in.ValidRefs(true, false) || o.Proof.Goal != start(b, s).Proof.Goal {
		return q, agent.ErrInvalid
	}
	q.Parent = in.CallID
	q.Refs = append([]string{}, in.Refs...)
	q.PriorDigest = collection.Digest(obs.Output)
	q.Project = o.Proof.Project
	q.After = o.Proof.After
	if ref == SamplesRef() && obs.Tool == SamplesRef() && len(in.Refs) == 1 && in.Refs[0] == "next" && o.NextAvailable && collection.ValidID(o.Proof.Next) {
		q.After = o.Proof.Next
		return q, nil
	}
	for _, v := range in.Refs {
		if !agent.ValidLocalRef(v) {
			return q, agent.ErrInvalid
		}
		n, _ := strconv.Atoi(v[1:])
		if n > len(o.Rows) {
			return q, agent.ErrInvalid
		}
		q.Pins = append(q.Pins, o.Proof.Pins[n-1])
	}
	switch ref {
	case SamplesRef():
		if obs.Tool != DiscoverRef() || o.Status != "READY" || len(q.Pins) != 1 || len(o.Rows) != 1 || o.Incomplete || !collection.ValidID(q.Pins[0].Project) {
			return q, agent.ErrInvalid
		}
		q.Project = q.Pins[0].Project
	case InspectRef():
		if obs.Tool != SamplesRef() || len(q.Pins) < 2 || len(q.Pins) > 5 {
			return q, agent.ErrInvalid
		}
	case AssessmentRef():
		if obs.Tool != InspectRef() || len(q.Pins) != 1 || len(q.Pins[0].Saved) == 0 || len(q.Pins[0].Saved) > 5 {
			return q, agent.ErrInvalid
		}
	default:
		return q, agent.ErrInvalid
	}
	if b.MessageGoal.ProjectID != "" && q.Project != b.MessageGoal.ProjectID {
		return q, research.ErrForbidden
	}
	return q, nil
}
func (g *Gateway) InvokeObserved(ctx context.Context, ref commercetool.ToolRef, m commercetool.CallMetadata, b agent.Binding, obs agent.Observation, in agent.ObservationInput) (commercetool.Result, error) {
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || !b.Valid() || b.ContextKind != agent.MessageGoalContextKind || obs.Step < 1 || obs.CallID != agent.StepCallID(m.AgentRunID, obs.Step) || m.CallID == obs.CallID {
		return commercetool.Result{}, guard(agent.ErrInvalid)
	}
	s := collection.Scope{OrganizationID: id.TenantID, ActorID: id.UserID, MemberID: id.EffectiveMemberID}
	q, e := resolve(ref, b, s, obs, in)
	if e != nil {
		return commercetool.Result{}, guard(e)
	}
	return g.invoke(ctx, ref, m, q)
}
func (g *Gateway) invoke(ctx context.Context, ref commercetool.ToolRef, m commercetool.CallMetadata, q request) (commercetool.Result, error) {
	raw, e := json.Marshal(q)
	if e != nil {
		return commercetool.Result{}, guard(e)
	}
	return g.bound.Invoke(ctx, commercetool.Call{Tool: ref, Metadata: m, Arguments: raw})
}
func (g *Gateway) Execute(ctx context.Context, e commercetool.ExecutionEnvelope, raw json.RawMessage) (commercetool.ExecutionResult, error) {
	var q request
	problems, err := strict.UnmarshalStrict(raw, &q)
	if err != nil || len(problems) > 0 {
		return commercetool.ExecutionResult{}, guard(agent.ErrInvalid)
	}
	b, err := agent.NewMessageGoalBinding(q.Conversation, q.Message, q.Member, q.BoundProject)
	if err != nil {
		return commercetool.ExecutionResult{}, guard(err)
	}
	s, err := verifyPrincipal(ctx, b, e.Principal())
	if err != nil {
		return commercetool.ExecutionResult{}, guard(err)
	}
	wire, err := g.read(ctx, e.Tool(), b, s, q)
	if err != nil {
		return commercetool.ExecutionResult{}, guard(err)
	}
	return commercetool.ExecutionResult{Output: wire}, nil
}
func guard(err error) error {
	code := commercetool.ErrorDependencyUnavailable
	switch {
	case errors.Is(err, research.ErrForbidden), errors.Is(err, pc.ErrForbidden), errors.Is(err, collection.ErrForbidden):
		code = commercetool.ErrorPermissionDenied
	case errors.Is(err, research.ErrArchived), errors.Is(err, research.ErrNotFound), errors.Is(err, pc.ErrNotFound):
		code = commercetool.ErrorNotFound
	case errors.Is(err, agent.ErrInvalid), errors.Is(err, research.ErrInvalid):
		code = commercetool.ErrorInvalidInput
	case errors.Is(err, agent.ErrConflict), errors.Is(err, research.ErrConflict):
		code = commercetool.ErrorFailedPrecondition
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		code = commercetool.ErrorDeadlineExceeded
	}
	return commercetool.NewError(code, "saved research is unavailable", err)
}

// Revalidate never invokes a model or appends audit events. Re-derive every
// owner observation, including empty results, from the same recorded lineage.
// Changed data, access loss or unverifiable reads hide the whole conclusion.
func (g *Gateway) Revalidate(ctx context.Context, b agent.Binding, obs []agent.Observation) error {
	return g.verify(ctx, b, obs, false)
}

// AuthorizeReadback checks historical evidence without replaying model calls,
// spending, or producing audit events. A negative or incomplete finding must
// still match today's visibility. A positive finding keeps its original pins.
func (g *Gateway) AuthorizeReadback(ctx context.Context, b agent.Binding, obs []agent.Observation) error {
	return g.verify(ctx, b, obs, true)
}
func (g *Gateway) verify(ctx context.Context, b agent.Binding, obs []agent.Observation, readback bool) error {
	if !b.Valid() || b.ContextKind != agent.MessageGoalContextKind || len(obs) == 0 || len(obs) > 64 {
		return agent.ErrInvalid
	}
	var prior = map[string]agent.Observation{}
	checked := 0
	historical := false
	for _, item := range obs {
		if !known(item.Tool) {
			if item.Tool == (commercetool.ToolRef{}) {
				continue
			}
			return agent.ErrInvalid
		}
		if _, dup := prior[item.CallID]; dup || !agent.ValidID(item.CallID) {
			return agent.ErrInvalid
		}
		saved, e := parse(item)
		if e != nil {
			return e
		}
		principal, e := g.deps.PrincipalResolver.ResolvePrincipal(ctx)
		if e != nil {
			return e
		}
		perm := pc.PermissionRead
		if item.Tool == InspectRef() {
			perm = authz.PermissionLocalAgentWrite
		}
		if e = g.deps.Authorizer.Authorize(ctx, principal, commercetool.PermissionRequirement{Permission: perm}); e != nil {
			return e
		}
		s, e := verifyPrincipal(ctx, b, principal)
		if e != nil {
			return e
		}
		q := input(b)
		if item.Tool == DiscoverRef() && saved.Proof.SavedQueries != nil {
			q.IncludeSavedQueries = true
		}
		if item.Tool != DiscoverRef() {
			prev, ok := prior[saved.Proof.Parent]
			if !ok {
				return agent.ErrInvalid
			}
			q, e = resolve(item.Tool, b, s, prev, agent.ObservationInput{CallID: prev.CallID, Refs: saved.Proof.Refs})
			if e != nil {
				return e
			}
		}
		if saved.Proof.Goal != start(b, s).Proof.Goal {
			return research.ErrForbidden
		}
		handled := false
		if readback {
			var h bool
			handled, h, e = g.pinnedReadback(ctx, item.Tool, s, q, saved)
			if e != nil {
				return e
			}
			historical = historical || h
		}
		if !handled {
			got, e := g.read(ctx, item.Tool, b, s, q)
			if e != nil {
				return e
			}
			normalized, e := json.Marshal(saved)
			if e != nil || !bytes.Equal(got, normalized) {
				return agent.ErrConflict
			}
		}
		prior[item.CallID] = item
		checked++
	}
	if checked == 0 {
		return agent.ErrInvalid
	}
	if historical {
		return ErrHistorical
	}
	return nil
}

var _ agent.ObservationToolGateway = (*Gateway)(nil)
