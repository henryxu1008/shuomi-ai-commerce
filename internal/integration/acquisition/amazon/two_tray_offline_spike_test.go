package amazon

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

// Synthetic HTML only. Verify the shipped parser and versioned evidence mapping independently.
func TestOfflineTwoTrayEvidenceMapping(t *testing.T) {
	observedAt := time.Date(2026, 12, 15, 4, 0, 0, 0, time.UTC)
	for _, sample := range []struct {
		asin, dimensions, material, layout string
		price                              float64
	}{
		{"B000000101", "10 x 6 x 1 in", "Bamboo", "3 fixed compartments", 14.99},
		{"B000000102", "11 x 7 x 1.2 in", "ABS plastic", "4 fixed compartments", 18.49},
	} {
		t.Run(sample.asin, func(t *testing.T) {
			header := fmt.Sprintf(`<input id="ASIN" value="%s"><span id="productTitle">Synthetic desk tray</span><img id="landingImage" src="https://m.media-amazon.com/images/fixture.jpg"><div id="availability">In Stock</div>`, sample.asin)
			table := fmt.Sprintf(`<table id="productDetails_techSpec_section_1"><tr><th>Product dimensions</th><td>%s</td></tr><tr><th>Main material</th><td>%s</td></tr><tr><th>Compartment design</th><td>%s</td></tr><tr><th>Sales unit</th><td>1 tray</td></tr></table>`, sample.dimensions, sample.material, sample.layout)
			buyBox := fmt.Sprintf(`<div id="corePriceDisplay_desktop_feature_div"><span class="a-price"><span class="a-offscreen">$%.2f</span></span></div>`, sample.price)
			evidence, err := ParseProduct(header+table+buyBox, "us", sample.asin, observedAt)
			if err != nil {
				t.Fatal(err)
			}
			if len(evidence.Attributes) != 1 || evidence.Attributes["productDetails_techSpec_section_1"] == "" ||
				!evidence.HasDisplayedPrice() || evidence.Price != sample.price || evidence.Currency != "USD" {
				t.Fatalf("shipped parser did not return the expected unstructured baseline: %+v", evidence)
			}

			// Inject the verified names and values into the existing mapping, without replacing the parser.
			specs := map[string]string{
				"Product dimensions": sample.dimensions,
				"Main material":      sample.material,
				"Compartment design": sample.layout,
				"Sales unit":         "1 tray",
			}
			evidence.Attributes = specs
			envelope, err := evidence.Envelope("offline-item-" + sample.asin)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := sourcing.ToSnapshot(envelope)
			if err != nil {
				t.Fatal(err)
			}
			expected := map[string]string{
				"sourceUrl":    "https://www.amazon.com/dp/" + sample.asin,
				"capturedAt":   observedAt.Format(time.RFC3339Nano),
				"availability": "available",
			}
			for name, value := range specs {
				expected[name] = value
			}
			got := map[string]string{}
			for _, attribute := range snapshot.Attributes {
				got[attribute.Name] = attribute.Value
			}
			if !reflect.DeepEqual(got, expected) {
				t.Fatalf("snapshot attributes = %#v, want %#v", got, expected)
			}
			if len(snapshot.Variants) != 1 || snapshot.Variants[0].SourceID != sample.asin ||
				snapshot.Variants[0].Price == nil || snapshot.Variants[0].Price.Amount != sample.price ||
				snapshot.Variants[0].Price.Currency != "USD" {
				t.Fatalf("snapshot offer lost exact ASIN or price: %+v", snapshot.Variants)
			}
			if len(snapshot.Sources) != 1 || snapshot.Sources[0].SourceID != "us:"+sample.asin ||
				snapshot.Sources[0].Checksum == "" || snapshot.Sources[0].Detail != "offline-item-"+sample.asin {
				t.Fatalf("snapshot lost original evidence identity: %+v", snapshot.Sources)
			}

			deal, err := ParseProduct(header+table+`<span id="priceblock_dealprice">$9.99</span>`, "us", sample.asin, observedAt)
			if err != nil || !deal.HasDisplayedPrice() || deal.Price != 9.99 {
				t.Fatalf("expected existing mapping to admit deal-only amount without comparable price proof: %+v %v", deal, err)
			}
			unrelated, err := ParseProduct(header+table+`<aside id="cross-sell"><span class="a-price"><span class="a-offscreen">$8.99</span></span></aside>`, "us", sample.asin, observedAt)
			if err != nil || !unrelated.HasDisplayedPrice() || unrelated.Price != 8.99 {
				t.Fatalf("expected existing fallback to read unrelated price: %+v %v", unrelated, err)
			}
		})
	}
}
