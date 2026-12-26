// Package goalread adapts existing private Research owners to governed, read-only
// tools. It owns neither an agent nor any durable business data.
package goalread

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	strict "sigs.k8s.io/json"
)

type ProjectReader interface {
	List(context.Context, pc.Scope, pc.Query) (pc.Page, error)
	Get(context.Context, pc.Scope, string) (pc.View, error)
}
type ResearchReader interface {
	ReadGoalEvidence(context.Context, collection.Scope, string, research.AnalysisChoice) (research.GoalEvidence, error)
	AuthorizeAnalysisProject(context.Context, collection.Scope, string, bool) error
	List(context.Context, collection.Scope, string, string) (research.Page, error)
	Assessments(context.Context, collection.Scope, string, string, int64) (research.AssessmentPage, error)
	ReadAssessment(context.Context, collection.Scope, string, string, string) (research.AssessmentView, error)
}
type Inspector interface {
	AuthorizeHistory(context.Context, agent.Binding) (collection.Scope, error)
	Prepare(context.Context, string, []research.AnalysisChoice) (agent.Binding, analysis.Inspection, error)
}

const version = "v1.0.0"

func tool(s string) commercetool.ToolRef {
	return commercetool.ToolRef{ID: "product.research.goal_" + s, Version: version}
}
func DiscoverRef() commercetool.ToolRef   { return tool("discover") }
func SamplesRef() commercetool.ToolRef    { return tool("samples") }
func InspectRef() commercetool.ToolRef    { return tool("inspect") }
func AssessmentRef() commercetool.ToolRef { return tool("assessment") }
func known(r commercetool.ToolRef) bool {
	return r == DiscoverRef() || r == SamplesRef() || r == InspectRef() || r == AssessmentRef()
}

// Only public fields reach the planner. Local row refs are ordinals, not IDs.
type row struct {
	Ref                       string       `json:"ref"`
	Title                     string       `json:"title,omitempty"`
	SourceKind                string       `json:"sourceKind,omitempty"`
	Site                      string       `json:"site,omitempty"`
	CapturedAt                string       `json:"capturedAt,omitempty"`
	Price                     *float64     `json:"price,omitempty"`
	Currency                  string       `json:"currency,omitempty"`
	PriceBasis                string       `json:"priceBasis,omitempty"`
	Pack                      string       `json:"pack,omitempty"`
	Unit                      string       `json:"unit,omitempty"`
	AssessmentAvailable       bool         `json:"assessmentAvailable,omitempty"`
	AssessmentLookupSupported bool         `json:"assessmentLookupSupported,omitempty"`
	AssessmentState           string       `json:"assessmentState,omitempty"`
	CurrentSaved              int          `json:"currentSaved,omitempty"`
	HistoricalSaved           int          `json:"historicalSaved,omitempty"`
	Applicability             string       `json:"applicability,omitempty"`
	CostStatus                string       `json:"costStatus,omitempty"`
	Contribution              string       `json:"contribution,omitempty"`
	ContributionCurrency      string       `json:"contributionCurrency,omitempty"`
	Assumptions               *assumptions `json:"assumptions,omitempty"`
	Gaps                      []string     `json:"gaps,omitempty"`
}
type assumptions struct {
	Channel          string `json:"channel,omitempty"`
	Fulfillment      string `json:"fulfillment,omitempty"`
	Specification    string `json:"specification,omitempty"`
	Quantity         string `json:"quantity,omitempty"`
	SalesPrice       string `json:"salesPrice,omitempty"`
	RefundRate       string `json:"refundRate,omitempty"`
	PurchaseCurrency string `json:"purchaseCurrency,omitempty"`
	ExchangeRate     string `json:"exchangeRate,omitempty"`
	SalesAsOf        string `json:"salesAsOf,omitempty"`
}
type public struct {
	Status        string   `json:"status"`
	Rows          []row    `json:"rows"`
	Warnings      []string `json:"warnings"`
	NextAvailable bool     `json:"nextAvailable"`
	Incomplete    bool     `json:"incomplete"`
}

// proof is private checkpoint material, never a model-generated argument.
type pin struct {
	Lookup              bool                       `json:"lookup,omitempty"`
	Saved               []savedPin                 `json:"saved,omitempty"`
	InventoryIncomplete bool                       `json:"inventoryIncomplete,omitempty"`
	Product             *agent.SelectionProductRef `json:"product,omitempty"`
	Project             string                     `json:"project,omitempty"`
	Choice              *research.AnalysisChoice   `json:"choice,omitempty"`
	Source              string                     `json:"source,omitempty"`
	Assessment          *research.AssessmentRef    `json:"assessment,omitempty"`
}
type savedPin struct {
	Ref           research.AssessmentRef `json:"ref"`
	Applicability string                 `json:"applicability"`
}
type proof struct {
	InspectionDigest string               `json:"inspectionDigest,omitempty"`
	Goal             string               `json:"goal"`
	Parent           string               `json:"parent,omitempty"`
	Refs             []string             `json:"refs,omitempty"`
	Project          string               `json:"project,omitempty"`
	After            string               `json:"after,omitempty"`
	Next             string               `json:"next,omitempty"`
	Pins             []pin                `json:"pins"`
	SavedQueries     *SavedQueryInventory `json:"savedQueries,omitempty"`
}
type output struct {
	public
	Proof proof `json:"proof"`
}

func start(b agent.Binding, s collection.Scope) output {
	return output{public: public{Rows: []row{}, Warnings: []string{}, Status: "READY"}, Proof: proof{Goal: collection.Digest(struct {
		B agent.Binding
		S collection.Scope
	}{b, s}), Pins: []pin{}}}
}
func (o *output) add(r row, p pin) {
	r.Ref = "s" + strconv.Itoa(len(o.Rows)+1)
	o.Rows = append(o.Rows, r)
	o.Proof.Pins = append(o.Proof.Pins, p)
}
func parse(obs agent.Observation) (output, error) {
	var o output
	if !known(obs.Tool) || obs.AuditStatus != commercetool.AuditStatusRecorded || obs.NotDispatched || obs.InvocationID != "" || len(obs.Output) == 0 || len(obs.Output) > 48<<10 {
		return o, agent.ErrInvalid
	}
	problems, e := strict.UnmarshalStrict(obs.Output, &o)
	if e != nil || len(problems) > 0 || o.Status == "" || o.Rows == nil || len(o.Rows) > agent.MaxObservationRefs || len(o.Rows) != len(o.Proof.Pins) || o.Proof.Goal == "" {
		return output{}, agent.ErrInvalid
	}
	for i, r := range o.Rows {
		if r.Ref != "s"+strconv.Itoa(i+1) {
			return output{}, agent.ErrInvalid
		}
	}
	return o, nil
}

// RecordedRead checks an existing audit result for usage classification only.
// It never authorizes disclosure of the saved rows or a new read.
func RecordedRead(scope agent.Scope, binding agent.Binding, obs agent.Observation) bool {
	s := collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: binding.MessageGoal.MemberID}
	if !binding.Valid() || binding.ContextKind != agent.MessageGoalContextKind || s.Validate() != nil || obs.ObservedUsage != nil {
		return false
	}
	o, err := parse(obs)
	return err == nil && o.Proof.Goal == start(binding, s).Proof.Goal
}

func LocalRefs(obs agent.Observation) ([]string, error) {
	o, e := parse(obs)
	if e != nil {
		return nil, e
	}
	refs := make([]string, 0, len(o.Rows))
	for _, r := range o.Rows {
		refs = append(refs, r.Ref)
	}
	return refs, nil
}

// ModelRefs publishes only opaque run-local row/page handles; the caller
// cannot manufacture a next page by appending a cursor or a database id.
func ModelRefs(obs agent.Observation) ([]string, error) {
	o, e := parse(obs)
	if e != nil {
		return nil, e
	}
	refs := make([]string, 0, len(o.Rows)+1)
	for _, r := range o.Rows {
		refs = append(refs, r.Ref)
	}
	if o.NextAvailable {
		refs = append(refs, "next")
	}
	return refs, nil
}
func ModelOutput(obs agent.Observation) (json.RawMessage, error) {
	o, e := parse(obs)
	if e != nil {
		return nil, e
	}
	return json.Marshal(o.public)
}
func safe(v string, n int) string {
	if !utf8.ValidString(v) || len(v) > n || strings.IndexFunc(v, unicode.IsControl) >= 0 || strings.Contains(v, "://") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "data:") {
		return ""
	}
	return v
}
