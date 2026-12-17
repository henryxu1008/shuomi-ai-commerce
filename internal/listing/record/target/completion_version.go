package target

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/description"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/completiondraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// WalmartCompletionCopy is the complete text-only projection shared by the
// unsaved preview and explicit adoption. It is not a validated marketplace SKU.
type WalmartCompletionCopy struct {
	ProductName      string `json:"productName"`
	ShortDescription string `json:"shortDescription"`
}

func WalmartCopy(content completiondraft.Content) WalmartCompletionCopy {
	return WalmartCompletionCopy{ProductName: content.Title, ShortDescription: description.PlainText(content.Description, content.DescriptionFormat)}
}

type CompletionDraftSelection struct {
	RecordID string `json:"recordId"`
	Revision int64  `json:"revision"`
}
type TargetCompletionVersionReader interface {
	ReadVersion(context.Context, collection.Scope, string) (completiondraft.Record, error)
}

func validateCompletionVersion(input TargetInput, source preparation.SourceItem, saved completiondraft.Record) error {
	ref := input.CompletionDraft
	if input.Walmart != nil {
		if ref == nil || !collection.ValidID(ref.RecordID) || ref.Revision < 1 || saved.ID != ref.RecordID || saved.Revision != ref.Revision || saved.Source != source || input.SourceID != source.ID {
			return ErrConflict
		}
		// Only explicit text adoption is supported. Structured candidate facts
		// remain in CompletionDraft and must be entered/checked separately.
		copy := WalmartCopy(saved.Content)
		for _, sku := range input.Walmart.SKUs {
			if sku.Visible["productName"] != copy.ProductName || sku.Visible["shortDescription"] != copy.ShortDescription {
				return ErrConflict
			}
		}
		return nil
	}
	if ref == nil || input.TikTok == nil || !collection.ValidID(ref.RecordID) || ref.Revision < 1 || saved.ID != ref.RecordID || saved.Revision != ref.Revision || saved.Source != source || input.SourceID != source.ID || input.TikTok.Title != saved.Content.Title || input.TikTok.Description != description.PlainText(saved.Content.Description, saved.Content.DescriptionFormat) {
		return ErrConflict
	}
	return nil
}
