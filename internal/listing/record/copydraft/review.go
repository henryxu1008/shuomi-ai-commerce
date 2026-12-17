package copydraft

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// This is a maximum local age for reviewed evidence, not Walmart's validity
// period. A currently configured version and exact bound rule remain required.
const RuleUseWindow = 24 * time.Hour

type ReviewInput struct {
	DraftID          string             `json:"draftId"`
	ExpectedRevision int64              `json:"expectedRevision"`
	RuleRecordID     string             `json:"ruleRecordId"`
	SourceSKU        string             `json:"sourceSKU"`
	Identifier       walmart.Identifier `json:"identifier"`
	Condition        string             `json:"condition"`
	Price            string             `json:"price"`
	ShippingWeight   string             `json:"shippingWeight"`
	MainImageID      string             `json:"mainImageId"`
	Values           map[string]string  `json:"values"`
	EnglishConfirmed bool               `json:"englishConfirmed"`
}

type ReviewConfirm struct {
	ReviewInput
	Digest string `json:"digest"`
}

var positiveDecimal = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func precisePositive(s string) bool {
	return len(s) <= 24 && positiveDecimal.MatchString(s) && strings.Trim(s, "0.") != ""
}

func inputText(s string, max int) bool {
	return len(s) > 0 && len(s) <= max && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (v ReviewInput) Valid() bool {
	if !collection.ValidID(v.DraftID) || v.ExpectedRevision < 1 || v.ExpectedRevision >= MaxRevision || !collection.ValidID(v.RuleRecordID) ||
		!inputText(v.SourceSKU, 512) || !inputText(v.Condition, 128) || !inputText(v.Identifier.ID, 128) || !inputText(v.Identifier.Type, 16) ||
		!authidentity.IsBoundedIdentifier(v.MainImageID) || !precisePositive(v.Price) || !precisePositive(v.ShippingWeight) ||
		!v.EnglishConfirmed || v.Values == nil || len(v.Values) > walmart.MaxCompletionFields {
		return false
	}
	for f, value := range v.Values {
		if !inputText(f, 96) || !inputText(value, 1024) {
			return false
		}
	}
	b, err := json.Marshal(v)
	return err == nil && len(b) <= 12*1024
}

func (v ReviewConfirm) Valid() bool { return v.ReviewInput.Valid() && ValidProof(v.Digest) }

func (a Target) ReviewHash(v ReviewConfirm) string {
	return collection.Digest(struct {
		Command, Target string
		Body            ReviewConfirm
	}{"walmart-copy-review-v1", a.ID(), v})
}

type RuleRef struct {
	ID          string    `json:"id"`
	ProductType string    `json:"productType"`
	Version     string    `json:"version"`
	ObservedAt  time.Time `json:"observedAt"`
	Hash        string    `json:"hash"`
}

func (r RuleRef) Valid() bool {
	return collection.ValidID(r.ID) && inputText(r.ProductType, 200) && inputText(r.Version, 128) && !r.ObservedAt.IsZero() && ValidProof(r.Hash)
}

func (r RuleRef) Fresh(now time.Time) bool {
	return r.Valid() && !now.IsZero() && !now.Before(r.ObservedAt) && now.Before(r.ObservedAt.Add(RuleUseWindow))
}

// LocalReview attests the exact prepared text and field values under a local
// rule and approved-media snapshot. It cannot grant submission in any
// platform path. WireHash proves deterministic build only; no payload is kept.
type LocalReview struct {
	Input           ReviewInput `json:"input"`
	Rule            RuleRef     `json:"rule"`
	Digest          string      `json:"digest"`
	ImageHash       string      `json:"imageHash"`
	RuleBindingHash string      `json:"ruleBindingHash"`
	WireHash        string      `json:"wireHash"`
}

func (r LocalReview) Valid() bool {
	return r.Input.Valid() && r.Rule.Valid() && r.Input.RuleRecordID == r.Rule.ID && ValidProof(r.Digest) && ValidProof(r.ImageHash) && ValidProof(r.RuleBindingHash) && ValidProof(r.WireHash)
}

func (r LocalReview) Confirm() ReviewConfirm {
	return ReviewConfirm{ReviewInput: r.Input, Digest: r.Digest}
}

func (c Commit) RequestHash() string {
	if c.Review != nil {
		return c.Target.ReviewHash(c.Review.Confirm())
	}
	return c.Target.RequestHash(c.Input)
}

// For plain text, the historical JSON shape and hash are unchanged.
type Document struct {
	Text
	LocalReview *LocalReview `json:"localReview,omitempty"`
}

func (r Revision) Document() Document { return Document{Text: r.Content, LocalReview: r.LocalReview} }

func ValidateDocument(r Revision) error {
	if !r.Valid() {
		return preparation.ErrInvalid
	}
	doc, err := json.Marshal(r.Document())
	if err != nil || len(doc) > 60*1024 {
		return preparation.ErrInvalid
	}
	return nil
}
