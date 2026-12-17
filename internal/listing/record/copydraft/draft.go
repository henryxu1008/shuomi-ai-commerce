// Package copydraft owns incomplete local text revisions. Its records are not
// listing Targets, approval receipts, or external submissions.
package copydraft

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/completiondraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"golang.org/x/text/language"
)

const (
	Platform          = "walmart"
	Market            = "walmart-us"
	Language          = "en-US"
	MaxRevision int64 = 1<<53 - 1
)

var ErrUnknown = errors.New("destination copy save outcome unknown; read the original command")

type Text struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

type SaveInput struct {
	ReceiptID        string `json:"receiptId"`
	OriginProof      string `json:"originProof"`
	TargetProof      string `json:"targetProof"`
	ExpectedRevision int64  `json:"expectedRevision"`
	Content          Text   `json:"content"`
}

func ValidProof(v string) bool {
	if len(v) != 64 || strings.ToLower(v) != v {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}

func (v Text) validate(id string) error {
	return (completiondraft.SaveInput{SourceID: id, Content: completiondraft.Content{Title: v.Title, Description: v.Description}}).Validate()
}

func (in SaveInput) Validate() error {
	if !collection.ValidID(in.ReceiptID) || !ValidProof(in.OriginProof) || !ValidProof(in.TargetProof) || in.ExpectedRevision < 0 || in.ExpectedRevision >= MaxRevision {
		return preparation.ErrInvalid
	}
	return in.Content.validate(in.ReceiptID)
}

// Target is actor and member scoped, not only tenant scoped. Walmart US and
// en-US are fixed by this slice, including in the persistence key.
type Target struct {
	Scope                       collection.Scope
	ItemID, ProductKey, StoreID string
}

func (v Target) Valid() bool {
	return v.Scope.Validate() == nil && collection.ValidID(v.ItemID) && authidentity.IsBoundedIdentifier(v.ProductKey) && collection.ValidID(v.StoreID)
}

func (v Target) ID() string {
	return collection.StableID("listing-target-copy-v1", v.Scope.OrganizationID, v.Scope.ActorID, v.Scope.MemberID,
		v.ItemID, v.ProductKey, Platform, v.StoreID, Market, Language)
}

func (a Target) RequestHash(in SaveInput) string {
	return collection.Digest(struct {
		Target string
		Input  SaveInput
	}{a.ID(), in})
}

// Origin freezes existing Listing and Review facts. It neither owns these
// facts nor carries authority once the original current permissions are gone.
type Origin struct {
	ReceiptID, SourceID, RecordID string
	RecordRevision                int64
	ProductVersion                uint64
	PublicationID, ProductHash    string
	ApplyReceiptID                string
	ApplyRevision                 uint64
	ApprovalHash                  string
	Language                      string
}

func (o Origin) Valid() bool {
	tag, err := language.Parse(o.Language)
	base, _, _ := tag.Raw()
	return collection.ValidID(o.ReceiptID) && collection.ValidID(o.SourceID) && collection.ValidID(o.RecordID) && o.RecordRevision > 0 &&
		o.ProductVersion > 0 && o.ProductVersion <= 1<<63-1 && authidentity.IsBoundedIdentifier(o.PublicationID) &&
		ValidProof(o.ProductHash) && collection.ValidID(o.ApplyReceiptID) && o.ApplyRevision > 0 && ValidProof(o.ApprovalHash) &&
		err == nil && base.String() != "und" && tag.String() == o.Language && len(o.Language) <= 128
}

func (o Origin) Proof(scope collection.Scope, item collection.Item) string {
	return collection.Digest(struct {
		Scope           collection.Scope
		ItemID, BatchID string
		Revision        int64
		Source          collection.Source
		Origin          Origin
	}{scope, item.ID, item.BatchID, item.Revision, item.Source, o})
}

type Revision struct {
	Target                                 Target
	Origin                                 Origin
	ID, CommandKey, InputHash, TargetProof string
	Revision                               int64
	Content                                Text
	LocalReview                            *LocalReview
	CreatedAt                              time.Time
}

func ID(scope collection.Scope, commandKey string) string {
	return collection.StableID("listing-target-copy-record-v1", scope.OrganizationID, scope.ActorID, scope.MemberID, commandKey)
}

func (r Revision) Valid() bool {
	return r.Target.Valid() && r.Origin.Valid() && r.ID == ID(r.Target.Scope, r.CommandKey) &&
		collection.ValidID(r.CommandKey) && ValidProof(r.InputHash) && ValidProof(r.TargetProof) &&
		r.Revision > 0 && r.Revision <= MaxRevision && !r.CreatedAt.IsZero() && r.Content.validate(r.Origin.ReceiptID) == nil &&
		(r.LocalReview == nil || r.LocalReview.Valid() && r.LocalReview.Input.ExpectedRevision+1 == r.Revision &&
			r.LocalReview.Confirm().DraftID != r.ID && r.Target.ReviewHash(r.LocalReview.Confirm()) == r.InputHash)
}

func (r Revision) State() string {
	if r.Origin.Language != Language && (strings.TrimSpace(r.Content.Title) == "" || strings.TrimSpace(r.Content.Description) == "") {
		return "pending_localization"
	}
	return "pending_completion"
}

type Commit struct {
	Target Target
	Item   collection.Item
	Origin Origin
	Key    string
	Input  SaveInput
	Review *LocalReview
	// The application supplies live original and destination access; this
	// callback does not consume the Product transaction or its connection.
	CheckAccess func(context.Context) error
}

func (c Commit) Valid() bool {
	return c.Target.Valid() && c.Origin.Valid() && c.Input.Validate() == nil && collection.ValidID(c.Key) &&
		c.Target.ItemID == c.Item.ID && collection.ValidID(c.Item.BatchID) && c.Item.ArchivedAt == nil && c.Item.Revision > 0 &&
		c.Item.Source.Kind == "own" && c.Item.Source.ProductKey == c.Target.ProductKey && c.Item.Source.Version > 0 &&
		c.Origin.ReceiptID == c.Input.ReceiptID && c.Origin.Proof(c.Target.Scope, c.Item) == c.Input.OriginProof && c.CheckAccess != nil &&
		(c.Review == nil || c.Review.Valid() && c.Review.Input.ExpectedRevision == c.Input.ExpectedRevision &&
			strings.TrimSpace(c.Input.Content.Title) != "" && strings.TrimSpace(c.Input.Content.Description) != "")
}

type Repository interface {
	Latest(context.Context, Target) (Revision, error)
	Command(context.Context, collection.Scope, string) (Revision, error)
	Append(context.Context, Commit) (Revision, error)
}
