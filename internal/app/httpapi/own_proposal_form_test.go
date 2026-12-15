package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
	"github.com/stretchr/testify/require"
)

func TestProposalFormRespectsRemovedCombination(t *testing.T) {
	f := proposalForm{Mode: "multiple", Removed: []string{`[["Size","M"],["Color","Blue"]]`}}
	attrs := map[string]string{"Color": "Blue", "Size": "M"}
	after := f
	after.Rows = []editorRow{{ID: "new", Attributes: attrs}}
	p := intake.Proposal{Variants: []intake.ProposedVariant{{Attributes: attrs}}}
	require.False(t, f.accepts(after, proposalInput{}, p, []string{"variants"}))
	f.Removed = []string{`[["Color","Blue"],["Size","S"]]`}
	after.Removed = f.Removed
	require.True(t, f.accepts(after, proposalInput{}, p, []string{"variants"}))
}

func TestProposalFormConfirmation(t *testing.T) {
	const photo = "https://example.org/p"
	input := proposalInput{Photos: []collection.OwnIntakeImage{{URL: photo}}}
	const body = `{"title":"A","description":"","brand":"","mode":"single","single":{"id":"id","sku":"s","currency":"USD","price":"9.9","stock":"0","images":[],"attributes":{}},"images":["https://example.org/p"],"commonImages":["https://example.org/p"],"specs":[],"attributes":[],"rows":[],"removed":[],"bulk":{"prefix":"","price":"","currency":"","stock":""},"generated":""}`
	f, err := readProposalForm(json.RawMessage(body), input)
	require.NoError(t, err)
	count := 0
	product := &collection.OwnProduct{Title: "A", Images: []string{photo}, Variants: []collection.OwnVariant{{Title: "A", SourceID: "id", SKU: "s", Currency: "USD", Price: 9.9, Stock: &count}}}
	require.True(t, f.confirms(product))
	product.Title = "B"
	require.False(t, f.confirms(product))
	product.Title = "A"
	product.Variants[0].Stock = nil
	require.False(t, f.confirms(product))
	_, err = readProposalForm(json.RawMessage(body), proposalInput{})
	require.Error(t, err)
	_, err = readProposalForm(json.RawMessage(body[:len(body)-1]+`,"privateBytes":"a"}`), input)
	require.Error(t, err)
	candidate := intake.Proposal{Title: &intake.Suggestion{Value: "B"}}
	after := f
	after.Title = "B"
	require.True(t, f.accepts(after, input, candidate, []string{"title"}))
	withoutNumbers := after
	withoutNumbers.Single.Price, withoutNumbers.Single.Stock = "", ""
	require.False(t, f.accepts(withoutNumbers, input, candidate, []string{"title"}))
	qty := int64(2)
	candidate.Variants = []intake.ProposedVariant{{Attributes: map[string]string{}, StockSuggestion: &intake.StockSuggestion{Quantity: &qty, Evidence: "2 units"}}}
	after.Single.Stock = "2"
	require.False(t, f.accepts(after, input, candidate, []string{"title"}))
	require.True(t, f.accepts(after, input, candidate, []string{"title", "stock:1"}))
	after.Single.Stock = "0"
	after.Brand = "other"
	require.False(t, f.accepts(after, input, candidate, []string{"title"}))
}
