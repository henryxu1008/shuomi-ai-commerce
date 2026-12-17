package copydraft

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// Separate from copy revisions and formal listing Targets. All provider facts
// are server-captured and scoped to one owner/store and original product.
const RuleClaimWindow = 90 * time.Second

type RuleCaptureInput struct {
	DraftID          string `json:"draftId"`
	ExpectedRevision int64  `json:"expectedRevision"`
	ProductType      string `json:"productType"`
	Version          string `json:"version"`
}

func (in RuleCaptureInput) Valid() bool {
	return collection.ValidID(in.DraftID) && in.ExpectedRevision > 0 && in.ExpectedRevision < MaxRevision && inputText(in.ProductType, 200) && inputText(in.Version, 128)
}

type RuleSlot struct {
	Target  Target
	Lineage string
}

func (s RuleSlot) Valid() bool { return s.Target.Valid() && ValidProof(s.Lineage) }
func (r Revision) RuleSlot() RuleSlot {
	return RuleSlot{r.Target, collection.Digest(struct {
		Origin      Origin
		TargetProof string
	}{r.Origin, r.TargetProof})}
}

type RuleCaptureClaim struct {
	Head             Revision
	Item             collection.Item
	Input            RuleCaptureInput
	BindingHash, Key string
	CheckAccess      func(context.Context) error
}

func (c RuleCaptureClaim) Valid() bool {
	return c.Head.Valid() && c.Input.Valid() && c.Input.DraftID == c.Head.ID && c.Input.ExpectedRevision == c.Head.Revision &&
		c.Item.ID == c.Head.Target.ItemID && c.Item.Source.Kind == "own" && c.Item.Source.ProductKey == c.Head.Target.ProductKey &&
		c.Item.Revision > 0 && c.Item.ArchivedAt == nil && collection.ValidID(c.Item.BatchID) &&
		ValidProof(c.BindingHash) && collection.ValidID(c.Key) && c.CheckAccess != nil
}
func (c RuleCaptureClaim) ID() string {
	t := c.Head.Target.Scope
	return collection.StableID("listing-walmart-copy-rule-v1", t.OrganizationID, t.ActorID, t.MemberID, c.Key)
}
func (c RuleCaptureClaim) Hash() string {
	return collection.Digest(struct {
		Target, Lineage, Binding string
		Input                    RuleCaptureInput
	}{
		c.Head.Target.ID(), c.Head.RuleSlot().Lineage, c.BindingHash, c.Input})
}

type CapturedRule struct {
	Ref                  RuleRef
	BindingHash, RawHash string
	Snapshot             walmart.RuleSnapshot
}

func NewCapturedRule(c RuleCaptureClaim, r walmart.RuleSnapshot) (CapturedRule, bool) {
	var out CapturedRule
	r.ObservedAt = r.ObservedAt.UTC().Truncate(time.Microsecond)
	if r.Selection != (walmart.RuleSelection{FeedType: walmart.FullFeed, Version: c.Input.Version, ProductType: c.Input.ProductType}) ||
		!c.Valid() || r.Partial || r.Header.Locale != "en" || r.Header.BusinessUnit != "" && r.Header.BusinessUnit != "WALMART_US" ||
		r.Header.Version != r.Selection.Version || !fullRuleHeader(r.Header) || r.Validate() != nil {
		return out, false
	}
	raw := sha256.Sum256(r.Schema)
	out = CapturedRule{RuleRef{c.ID(), r.Selection.ProductType, r.Selection.Version, r.ObservedAt, r.Hash()}, c.BindingHash, hex.EncodeToString(raw[:]), r}
	return out, out.Valid()
}
func fullRuleHeader(h walmart.FeedHeader) bool {
	// Some official specs omit feedType; a declared value must agree with the requested full US category.
	return h.FeedType == "" || h.FeedType == walmart.FullFeed
}
func (r CapturedRule) Valid() bool {
	raw := sha256.Sum256(r.Snapshot.Schema)
	s := r.Snapshot
	return r.Ref.Valid() && ValidProof(r.BindingHash) && r.RawHash == hex.EncodeToString(raw[:]) &&
		s.Selection == (walmart.RuleSelection{FeedType: walmart.FullFeed, Version: r.Ref.Version, ProductType: r.Ref.ProductType}) &&
		!s.Partial && s.Header.Locale == "en" && (s.Header.BusinessUnit == "" || s.Header.BusinessUnit == "WALMART_US") &&
		s.Header.Version == s.Selection.Version && fullRuleHeader(s.Header) && s.ObservedAt.Equal(r.Ref.ObservedAt) && r.Ref.Hash == s.Hash() &&
		len(s.Schema) > 0 && len(s.Schema) <= walmart.MaxFeedBytes
}

type RuleCaptureState struct {
	ItemID      string   `json:"itemId"`
	StoreID     string   `json:"storeId"`
	Key         string   `json:"commandKey"`
	DraftID     string   `json:"draftId"`
	Revision    int64    `json:"revision"`
	ProductType string   `json:"productType"`
	State       string   `json:"state"`
	Rule        *RuleRef `json:"rule,omitempty"`
}

const (
	RulePending  = "pending"
	RuleStored   = "stored"
	RuleNotSaved = "not_saved"
)

type CapturedRuleRef struct {
	DBFresh     bool
	Rule        RuleRef
	BindingHash string
}

// Listing owns the protected evidence; the provider adapter never writes it.
type RuleCaptureRepository interface {
	ClaimRule(context.Context, RuleCaptureClaim) (RuleCaptureState, bool, error)
	FinishRule(context.Context, RuleCaptureClaim, *CapturedRule) (RuleCaptureState, error)
	RuleCommand(context.Context, RuleSlot, string) (RuleCaptureState, error)
	PendingRule(context.Context, RuleSlot) (RuleCaptureState, error)
	LatestCapturedRules(context.Context, RuleSlot) ([]CapturedRuleRef, error)
	LatestCapturedRuleType(context.Context, RuleSlot, string) (CapturedRuleRef, error)
	CapturedRule(context.Context, RuleSlot, string) (CapturedRule, error)
}
