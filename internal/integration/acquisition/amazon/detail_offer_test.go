package amazon

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/dataacquisition"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

const trayASIN = "B000000101"
const trayHead = `<input id="ASIN" value="B000000101"><span id="productTitle">Synthetic desk tray</span>
    <img id="landingImage" src="https://m.media-amazon.com/images/fixture.jpg"><div id="availability">In Stock</div>`
const trayUnit = `<table id="productDetails_techSpec_section_1"><tr><th>Sales unit</th><td>1 tray</td></tr></table>`
const trayRoot = "corePriceDisplay_desktop_feature_div"

func trayOffer(id, unit, amount string) string {
	return fmt.Sprintf(`<a data-asin="%s" href="/dp/%s">%s<span class="a-price"><span class="a-offscreen">%s</span></span></a>`, id, id, unit, amount)
}

func trayBlock(root, content string) string {
	return `<div id="` + root + `">` + content + `</div>`
}

func TestDetailOfferBinding(t *testing.T) {
	single := trayOffer(trayASIN, "1 tray", "$14.99")
	cheap := trayOffer(trayASIN, "1 tray", "$7.49")
	other := trayOffer("B000000102", "1 tray", "$7.49")
	pack := trayOffer(trayASIN, "per tray when buying a pack of 2", "$7.49")
	for _, root := range []string{trayRoot, "corePrice_feature_div", "apex_desktop", "priceblock_ourprice"} {
		for _, tc := range []struct {
			name, content string
			want          float64
		}{
			{"other-first", other + single, 14.99},
			{"other-last", single + other, 14.99},
			{"pack-first", pack + single, 14.99},
			{"pack-last", single + pack, 14.99},
			{"true-low-price", cheap, 7.49},
			{"low-price-with-other", trayOffer("B000000102", "1 tray", "$14.99") + cheap, 7.49},
			{"other-only", other, 0},
			{"pack-only", pack, 0},
			{"two-target-prices", single + cheap, 0},
			{"equal-duplicates", single + single, 0},
		} {
			t.Run(root+"/"+tc.name, func(t *testing.T) {
				checkTray(t, trayHead+trayUnit+trayBlock(root, tc.content), tc.want)
			})
		}
	}
}

func TestDetailOfferRequiresProof(t *testing.T) {
	single := trayOffer(trayASIN, "1 tray", "$14.99")
	scoped := trayBlock(trayRoot, single)
	bare := `<span class="a-price"><span class="a-offscreen">$7.49</span></span>`
	promo := trayBlock("priceblock_dealprice", trayOffer("B000000102", "1 tray", "$7.49"))
	rec := `<aside id="cross-sell">` + bare + `</aside>`
	root := `<div id="corePrice_feature_div" data-csa-c-asin="B000000101">`
	primary := strings.Replace(bare, "a-price", "a-price priceToPay", 1)
	for _, tc := range []struct {
		name, body string
		want       float64
	}{
		{"genuine-main", root + primary + "</div>", 7.49},
		{"outside-distractors", promo + rec + scoped, 14.99},
		{"absent", "", 0},
		{"unscoped", "<div>" + bare + "</div>", 0},
		{"unique-primary", trayBlock(trayRoot, bare), 7.49},
		{"recommendation", rec, 0},
		{"deal-only", promo, 0},
		{"legacy-deal-only", trayBlock("priceblock_dealprice", "$7.49"), 0},
		{"primary-text", `<span id="priceblock_ourprice">$14.99</span>` + promo, 14.99},
		{"wrapped-primary", trayBlock("apex_desktop", scoped), 14.99},
		{"qualified-wrapper", trayBlock("apex_desktop", "Members only "+scoped), 0},
		{"distinct-roots", scoped + root + primary + "</div>", 0},
		{"duplicate-root", scoped + scoped, 0},
		{"mismatched-link", strings.Replace(scoped, "/dp/"+trayASIN, "/dp/B000000102", 1), 0},
		{"wrong-parent", strings.Replace(root, trayASIN, "B000000102", 1) + single + "</div>", 0},
		{"sole-price-to-pay", trayBlock(trayRoot, primary), 7.49},
		{"marked-per-unit-first", root + `<span class="pricePerUnit">` + bare + `</span>` + strings.Replace(primary, "7.49", "14.99", 1) + "</div>", 14.99},
		{"marked-strike-first", root + "<del>" + bare + "</del>" + strings.Replace(primary, "7.49", "14.99", 1) + "</div>", 14.99},
		{"conditional-sibling", root + primary + " when buying two</div>", 0},
		{"contradictory-id", strings.Replace(scoped, "<a ", `<a data-asin="B000000102" `, 1), 0},
		{"explicitly-different-unit", strings.Replace(scoped, `class="a-price"`, `class="a-price" data-unit="2"`, 1), 0},
		{"foreign-region", `<div data-asin="B000000102">` + scoped + "</div>", 0},
		{"hidden-amount", strings.Replace(scoped, "a-offscreen", `a-offscreen" aria-hidden="true`, 1), 0},
		{"extra-amount", strings.Replace(scoped, "$14.99", `$14.99</span><span aria-hidden="true">$7.49`, 1), 0},
		{"currency-absent", strings.Replace(scoped, "$14.99", "14.99", 1), 0},
		{"ambiguous-number", strings.Replace(scoped, "$14.99", "$1,49", 1), 0},
		{"missing-unit", trayBlock(trayRoot, trayOffer(trayASIN, "", "$7.49")), 0},
		{"quantity", trayBlock(trayRoot, trayOffer(trayASIN, "2 trays", "$7.49")), 0},
		{"unit-price", root + strings.Replace(primary, "priceToPay", "priceToPay pricePerUnit", 1) + "</div>", 0},
		{"ambiguous-currency", strings.Replace(scoped, "$14.99", "CAD $14.99", 1), 0},
		{"currency-meta", root + `<meta itemprop="priceCurrency" content="CAD">` + primary + "</div>", 0},
		{"range", strings.Replace(scoped, "$14.99", "$7.49 – $14.99", 1), 0},
		{"conditional", strings.Replace(scoped, "$14.99", "$7.49 with coupon", 1), 0},
		{"promo-in-same-block", trayBlock(trayRoot, trayBlock("priceblock_dealprice", "$7.49")+single), 0},
		{"qualified", strings.Replace(scoped, "<a ", `<a aria-label="other condition" `, 1), 0},
		{"struck", strings.Replace(scoped, "a-price", "a-price a-text-price", 1), 0},
		{"hidden", strings.Replace(scoped, "<a ", "<a hidden ", 1), 0},
		{"recommendation-wrapper", "<aside>" + scoped + "</aside>", 0},
		{"nested-deal", trayBlock("priceblock_dealprice", scoped), 0},
		{"duplicate-identity", `<input id="ASIN" value="B000000102">` + scoped, 0},
	} {
		t.Run(tc.name, func(t *testing.T) { checkTray(t, trayHead+trayUnit+tc.body, tc.want) })
	}
	t.Run("title-is-not-unit", func(t *testing.T) { checkTray(t, strings.Replace(trayHead, "Synthetic", "1 tray", 1)+scoped, 0) })
	t.Run("unrelated-unit", func(t *testing.T) { checkTray(t, trayHead+"<aside>"+trayUnit+"</aside>"+scoped, 0) })
	t.Run("unit-on-wrong-asin", func(t *testing.T) {
		checkTray(t, trayHead+strings.Replace(trayUnit, "<table ", `<table data-asin="B000000102" `, 1)+scoped, 0)
	})
	t.Run("pack-total", func(t *testing.T) {
		table := strings.Replace(trayUnit, "1 tray", "2 trays", 1)
		total := trayOffer(trayASIN, "2 trays", "$14.98")
		one := trayOffer(trayASIN, "1 tray", "$7.49")
		checkTray(t, trayHead+table+trayBlock(trayRoot, one+total), 14.98)
	})
	t.Run("hidden-unit-row", func(t *testing.T) {
		checkTray(t, trayHead+strings.Replace(trayUnit, "<tr>", "<tbody hidden><tr>", 1)+scoped, 0)
	})
	t.Run("wrong-identity", func(t *testing.T) {
		_, err := ParseProduct(strings.Replace(trayHead, trayASIN, "B000000102", 1)+trayUnit+scoped, "us", trayASIN, time.Unix(1, 0))
		require.ErrorIs(t, err, ErrUnsupported)
	})
	t.Run("two-identity-nodes", func(t *testing.T) {
		checkTray(t, trayHead+`<input id="ASIN" value="B000000102">`+scoped+trayUnit, 0)
	})
	t.Run("foreign-asin-on-subject", func(t *testing.T) {
		checkTray(t, strings.Replace(trayHead, "<input ", `<input data-asin="B000000102" `, 1)+scoped+trayUnit, 0)
	})
	t.Run("condition-on-wrapper", func(t *testing.T) {
		checkTray(t, trayHead+trayUnit+"<div>"+scoped+" minimum 3 items</div>", 0)
	})
	t.Run("conditional-direct-page", func(t *testing.T) {
		checkTray(t, trayHead+`<span id="availability">Offer for subscribers</span>`+bare, 0)
	})
	t.Run("plain-page", func(t *testing.T) { checkTray(t, trayHead+bare, 7.49) })
	t.Run("plain-page-with-body-attributes", func(t *testing.T) {
		checkTray(t, `<body id="a-page" class="a-aui" lang="en">`+trayHead+bare+"</body>", 7.49)
	})
	t.Run("plain-page-with-conditional-body", func(t *testing.T) {
		checkTray(t, `<body aria-label="conditional">`+trayHead+bare+"</body>", 0)
	})
	t.Run("plain-page-with-foreign-body", func(t *testing.T) {
		checkTray(t, `<body data-asin="B000000102">`+trayHead+bare+"</body>", 0)
	})
	t.Run("plain-page-condition", func(t *testing.T) { checkTray(t, trayHead+bare+" this week", 0) })
	t.Run("plain-page-foreign-offer", func(t *testing.T) {
		checkTray(t, trayHead+strings.Replace(bare, "<span ", `<span data-asin="B000000102" `, 1), 0)
	})
	t.Run("plain-page-recommendation", func(t *testing.T) { checkTray(t, trayHead+rec, 0) })
	t.Run("plain-page-conflict", func(t *testing.T) { checkTray(t, trayHead+bare+strings.Replace(bare, "7.49", "14.99", 1), 0) })
	t.Run("out-of-stock", func(t *testing.T) {
		e, err := ParseProduct(strings.Replace(trayHead, "In Stock", "Out of Stock", 1)+trayUnit+promo, "us", trayASIN, time.Unix(1, 0))
		require.NoError(t, err)
		require.Equal(t, "unavailable", e.Availability)
		require.Zero(t, e.Price)
		require.Empty(t, e.Currency)
		require.Contains(t, e.Missing, "currency")
	})
	t.Run("conflicting-units", func(t *testing.T) {
		head := trayHead + trayUnit + strings.Replace(trayUnit, "1 tray", "2 trays", 1)
		checkTray(t, head+scoped, 0)
		checkTray(t, head+`<span id="priceblock_ourprice">$14.99</span>`, 0)
	})
	t.Run("unknown-stock-no-invented-price", func(t *testing.T) {
		e, err := ParseProduct(strings.Replace(trayHead, "In Stock", "", 1)+trayUnit+rec, "us", trayASIN, time.Unix(1, 0))
		require.NoError(t, err)
		require.Equal(t, "unknown", e.Availability)
		require.Zero(t, e.Price)
		require.Empty(t, e.Currency)
		require.Contains(t, e.Missing, "price")
		require.Contains(t, e.Missing, "currency")
	})
}

func TestDetailOfferCompleteAmount(t *testing.T) {
	for _, tc := range []struct {
		site, label, currency string
		want                  float64
	}{
		{"ca", "USD $19.95", "USD", 19.95},
		{"us", "US$7.49", "USD", 7.49},
		{"us", "$7.49 / 2", "", 0},
		{"de", "1.234,56 €", "EUR", 1234.56},
		{"de", "12,5 €", "", 0},
		{"de", "1.234,5 €", "", 0},
		{"fr", "1\u202f234,56 €", "EUR", 1234.56},
		{"fr", "1 234,5 €", "", 0},
		{"in", "₹1,23,456.78", "INR", 123456.78},
	} {
		t.Run(tc.site+"/"+tc.label, func(t *testing.T) {
			raw := trayHead + trayBlock("priceblock_ourprice", `<span class="a-price"><span class="a-offscreen">`+tc.label+"</span></span>")
			e, err := ParseProduct(raw, tc.site, trayASIN, time.Unix(1, 0))
			if tc.want == 0 {
				require.ErrorIs(t, err, dataacquisition.ErrInvalid)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, e.Price)
			require.Equal(t, tc.currency, e.Currency)
		})
	}
}

func TestDetailOfferVisibleAndAccessibleAmount(t *testing.T) {
	const visible = `<span aria-hidden="true"><span class="a-price-symbol">$</span><span class="a-price-whole">19<span class="a-price-decimal">.</span></span><span class="a-price-fraction">95</span></span>`
	const amount = `<span class="a-price priceToPay" data-a-size="xl" data-a-color="base"><span class="a-offscreen">$19.95</span>` + visible + `</span>`
	const body = `<body id="a-page" class="a-aui" lang="en">` + trayHead + trayUnit
	const root = `<div id="corePriceDisplay_desktop_feature_div" class="a-section" data-csa-c-asin="B000000101">`
	for _, tc := range []struct {
		name, value string
		want        float64
	}{
		{"same", amount, 19.95},
		{"same-in-link", `<a href="/dp/B000000101" data-asin="B000000101">1 tray` + amount + "</a>", 19.95},
		{"same-with-base-style", strings.Replace(amount, "a-price priceToPay", "a-price", 1), 19.95},
		{"different-fraction", strings.Replace(amount, ">95<", ">49<", 1), 0},
		{"hidden-copy-condition", strings.Replace(amount, `aria-hidden="true"`, `aria-hidden="true" title="conditional"`, 1), 0},
		{"different-currency", strings.Replace(amount, ">$<", ">€<", 1), 0},
		{"different-product", strings.Replace(amount, `aria-hidden="true"`, `aria-hidden="true" data-asin="B000000102"`, 1), 0},
		{"with-second-quote", amount + amount, 0},
		{"with-unit-quote", `<span class="a-price-per-unit">` + strings.ReplaceAll(amount, "19", "7") + `</span>` + amount, 19.95},
		{"with-extra-condition", amount + " on subscription", 0},
		{"hidden-price", strings.Replace(amount, "<span ", `<span hidden `, 1), 0},
	} {
		t.Run(tc.name, func(t *testing.T) { checkTray(t, body+root+tc.value+"</div></body>", tc.want) })
	}
}

func TestDetailOfferBoundary(t *testing.T) {
	const legacy = `<span id="priceblock_ourprice">$7.49</span>`
	const price = `<span class="a-price"><span class="a-offscreen">$7.49</span></span>`
	const core = `<div id="corePrice_feature_div">` + price + "</div>"
	const condition = " per item in pack of 2"
	for _, tc := range []struct {
		name, body string
		want       float64
	}{
		{"sole-text-price", legacy, 7.49},
		{"adjacent-quantity", legacy + " when buying two", 0},
		{"adjacent-rate", legacy + condition, 0},
		{"adjacent-element", legacy + "<span>" + condition + "</span>", 0},
		{"adjacent-after-strike", legacy + "<del>$9.99</del>" + condition, 0},
		{"separate-strike", legacy + "<del>$9.99</del>", 7.49},
		{"leading-qualification", "<span>From</span>" + legacy, 0},
		{"core-text", core + condition, 0},
		{"core-leading", condition + core, 0},
		{"core-conditional-node", core + " <!--x--> <div><span>" + condition + "</span></div>", 0},
		{"wrapped-conditional", "<main>" + core + "</main>" + condition, 0},
		{"wrapped-positive", "<main>" + core + "</main>", 7.49},
		{"nested-root-conditional", trayBlock("apex_desktop", core) + "<span>" + condition + "</span>", 0},
		{"competing-direct-offer", core + price, 0},
		{"other-deal", legacy + trayBlock("priceblock_dealprice", "$6.99"), 7.49},
	} {
		t.Run(tc.name, func(t *testing.T) { checkTray(t, trayHead+tc.body, tc.want) })
	}
	for _, tag := range []string{"del", "s", "strike", "template", "aside", "a", "noscript"} {
		t.Run("untrusted-"+tag, func(t *testing.T) {
			checkTray(t, trayHead+"<"+tag+` id="corePrice_feature_div">`+price+"</"+tag+">", 0)
		})
	}
}

func TestDetailOfferAttributeIdentity(t *testing.T) {
	const anchor = `data-asin="B000000101" href="/dp/B000000101"`
	offer := trayBlock(trayRoot, trayOffer(trayASIN, "1 tray", "$7.49"))
	for _, tc := range []struct {
		name, attrs string
		want        float64
	}{
		{"control", anchor, 7.49},
		{"asin-last", strings.Replace(anchor, " href", ` data-asin="B000000102" href`, 1), 0},
		{"asin-first", `data-asin="B000000102" ` + anchor, 0},
		{"asin-case", anchor + ` DaTa-AsIn = 'B000000102'`, 0},
		{"asin-same", anchor + ` data-asin="B000000101"`, 0},
		{"href-last", anchor + ` href="/dp/B000000102"`, 0},
		{"href-first", `href="/dp/B000000102" ` + anchor, 0},
		{"href-case", anchor + "\nHREF='/dp/B000000102'", 0},
		{"href-unquoted", anchor + " href=/dp/B000000102", 0},
		{"asin-empty", anchor + " data-asin", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkTray(t, trayHead+trayUnit+strings.Replace(offer, anchor, tc.attrs, 1), tc.want)
		})
	}
	raw := trayHead + trayUnit + offer
	for _, tc := range []struct{ name, needle, extra string }{
		{"page-value", `value="B000000101"`, ` value="B000000102"`},
		{"page-name", `value="B000000101"`, ` name="ASIN" name="unrelated"`},
		{"root-id", `id="corePriceDisplay_desktop_feature_div"`, ` ID="priceblock_dealprice"`},
		{"conflicting-root", `id="corePriceDisplay_desktop_feature_div"`, ` data-csa-c-asin="B000000101" data-csa-c-asin="B000000102"`},
		{"amount-class", `class="a-price"`, ` class="a-text-price"`},
		{"label-class", `class="a-offscreen"`, ` class="a-hidden"`},
	} {
		t.Run(tc.name, func(t *testing.T) { checkTray(t, strings.Replace(raw, tc.needle, tc.needle+tc.extra, 1), 0) })
	}
	t.Run("markup-in-script-and-comment", func(t *testing.T) {
		checkTray(t, `<script>const x='<a href="a" href="b">';</script><!-- <input id="ASIN" value="a" value="b"> -->`+raw, 7.49)
	})
	t.Run("attribute-name-in-value", func(t *testing.T) {
		checkTray(t, strings.Replace(raw, "<input ", `<input name="value" `, 1), 7.49)
	})
	t.Run("conditional-body", func(t *testing.T) {
		checkTray(t, `<body data-unit="2">`+raw+"</body>", 0)
	})
	t.Run("unrelated-navigation", func(t *testing.T) {
		checkTray(t, `<nav><a href="/help" href="/support">Help</a></nav>`+raw, 7.49)
	})
	t.Run("unknown-stock", func(t *testing.T) {
		ambiguous := strings.Replace(raw, anchor, anchor+` href="/dp/B000000102"`, 1)
		e, err := ParseProduct(strings.Replace(ambiguous, "In Stock", "", 1), "us", trayASIN, time.Unix(1, 0))
		require.NoError(t, err)
		require.Equal(t, "unknown", e.Availability)
		require.Zero(t, e.Price)
		require.Empty(t, e.Currency)
		require.Contains(t, e.Missing, "price")
		require.Contains(t, e.Missing, "currency")
	})
}

func checkTray(t *testing.T, raw string, want float64) {
	t.Helper()
	e, err := ParseProduct(raw, "us", trayASIN, time.Unix(1, 0))
	if want == 0 {
		// In-stock evidence without a proven price must fail existing validation.
		require.ErrorIs(t, err, dataacquisition.ErrInvalid, "unexpected %v %s", e.Price, e.Currency)
		require.False(t, e.HasDisplayedPrice())
		return
	}
	require.NoError(t, err)
	require.True(t, e.HasDisplayedPrice())
	require.Equal(t, want, e.Price)
	require.Equal(t, "USD", e.Currency)
	envelope, err := e.Envelope("offline-item-" + trayASIN)
	require.NoError(t, err)
	snap, err := sourcing.ToSnapshot(envelope)
	require.NoError(t, err)
	require.Len(t, snap.Variants, 1)
	v := snap.Variants[0]
	require.Equal(t, trayASIN, v.SourceID)
	require.NotNil(t, v.Price)
	require.Equal(t, want, v.Price.Amount)
	require.Equal(t, "USD", v.Price.Currency)
}
