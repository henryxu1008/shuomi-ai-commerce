package amazon

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// Only the complete, unqualified amount is a quote. Keep the detail parser's
// existing marketplace precision and grouping (including Indian grouping).
var (
	detailDecimal = regexp.MustCompile(`^(?:[0-9]+|[0-9]{1,3}(?:,[0-9]{3})+)(?:\.[0-9]{1,3})?$`)
	// parsePrice treats a comma as a decimal separator only with two digits.
	detailContinental = regexp.MustCompile(`^(?:[0-9]+|[0-9]{1,3}(?:\.[0-9]{3})+)(?:,[0-9]{2})?$`)
	detailFrench      = regexp.MustCompile(`^[0-9]{1,3}(?: [0-9]{3})+(?:,[0-9]{2})?$`)
	detailIndian      = regexp.MustCompile(`^[0-9]{1,2}(?:,[0-9]{2})+,[0-9]{3}(?:\.[0-9]{1,2})?$`)
)

func detailAmount(text, site string) (float64, string) {
	if len(text) > 64 {
		return 0, ""
	}
	number := strings.TrimSpace(priceNumber.FindString(text))
	valid := detailDecimal.MatchString(number)
	switch site {
	case "fr", "de", "it", "es", "br":
		valid = valid || detailContinental.MatchString(number) || site == "fr" && detailFrench.MatchString(number)
	case "in":
		valid = valid || detailIndian.MatchString(number)
	}
	if !valid {
		return 0, ""
	}
	// parsePrice checks the marketplace symbol or explicit code. Also require
	// that the entire label contains just that currency and one amount.
	before, after, found := strings.Cut(text, number)
	if !found || before != "" && after != "" {
		return 0, ""
	}
	price, code := parsePrice(text, site)
	if price <= 0 || code == "" || site == "us" && code != "USD" {
		return 0, ""
	}
	marker := strings.TrimSpace(before + after)
	symbol := []rune(marker)
	if marker == code || len(symbol) == 1 && unicode.Is(unicode.Sc, symbol[0]) ||
		code == "USD" && (marker == "US$" || marker == "USD $") || code == "BRL" && marker == "R$" ||
		code == "AED" && marker == "د.إ" || code == "SAR" && marker == "ريال" {
		return price, code
	}
	return 0, ""
}

// An offer-specific label needs an independent product unit. Compare the
// complete value, without inferring quantities from the title or price text.
func detailUnit(doc *html.Node, asin string) (string, bool) {
	var unit string
	for table := range doc.Descendants() {
		id := attr(table, "id")
		if table.Data != "table" || (id != "productDetails_techSpec_section_1" && id != "productDetails_detailBullets_sections1") {
			continue
		}
		if !productRegion(table, asin) {
			return "", false
		}
		for row := range table.Descendants() {
			if row.Data != "tr" {
				continue
			}
			cells := searchContent(row)
			if len(cells) == 0 || cells[0].Data != "th" || plainSearchText(cells[0]) != "Sales unit" {
				continue
			}
			if unit != "" || len(cells) != 2 || cells[1].Data != "td" ||
				len(row.Attr)+len(cells[0].Attr)+len(cells[1].Attr) != 0 {
				return "", false
			}
			if row.Parent != table && (row.Parent.Parent != table || row.Parent.Data != "tbody" || len(row.Parent.Attr) != 0) {
				return "", false
			}
			unit = plainSearchText(cells[1])
			if unit == "" || len(unit) > 128 {
				return "", false
			}
		}
	}
	return unit, true
}

func matchesDetailASIN(n *html.Node, asin string) bool {
	for _, key := range []string{"data-asin", "data-csa-c-asin"} {
		if id := attr(n, key); id != "" && id != asin {
			return false
		}
	}
	return true
}

// Restrict price and unit evidence to the product itself. Unknown wrappers
// could be recommendations, separate offers or conditional price regions.
func productRegion(root *html.Node, asin string) bool {
	for n := root; n != nil; n = n.Parent {
		if qualifiedSearchPrice(n, nil) || attr(n, "aria-hidden") == "true" || !matchesDetailASIN(n, asin) {
			return false
		}
		if n.Data == "body" {
			return offerAttrs(n, "id", "class", "lang", "dir", "data-asin", "data-csa-c-asin")
		}
		if n != root {
			id := attr(n, "id")
			if n.Data != "div" && n.Data != "main" || id != "" && id != "apex_desktop" || len(searchContent(n)) != 1 {
				return false
			}
		}
		if !offerAttrs(n, "id", "class", "data-csa-c-asin", "data-asin") {
			return false
		}
		for _, class := range strings.Fields(attr(n, "class")) {
			if class != "a-section" && class != "a-row" && class != "a-spacing-none" {
				return false
			}
		}
	}
	return false
}

// Only the minimal product body can establish a direct price without a
// dedicated price region. Never descend into other parts of the document.
func directDetailPrice(body *html.Node, asin string) *html.Node {
	if body == nil || !productRegion(body, asin) {
		return nil
	}
	var price *html.Node
	seen := map[string]bool{}
	for _, n := range searchContent(body) {
		id := attr(n, "id")
		if seen[id] {
			return nil
		}
		seen[id] = true
		switch id {
		case "ASIN", "productTitle", "landingImage", "imgBlkFront", "availability", "availability-feature":
			if n.FirstChild != nil && (n.FirstChild != n.LastChild || n.FirstChild.Type != html.TextNode) {
				return nil
			}
		default:
			if price != nil || n.Data != "span" || attr(n, "class") != "a-price" {
				return nil
			}
			price = n
		}
	}
	return price
}

// Inner wrappers have a single content child (productRegion). At the body
// boundary a qualifier can still precede or follow the entire price block.
// Stop at a distinct product section, never at an arbitrary inline element.
func standaloneDetailRegion(root *html.Node) bool {
	// productRegion verified the chain through body.
	for root.Parent.Data != "body" {
		root = root.Parent
	}
	nodes := slices.DeleteFunc(searchContent(root.Parent), func(n *html.Node) bool {
		return n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || crossedOutSearchPrice(n))
	})
	i := slices.Index(nodes, root)
	return i >= 0 && (i == 0 || separateDetailSection(nodes[i-1])) &&
		(i+1 == len(nodes) || separateDetailSection(nodes[i+1]))
}

func separateDetailSection(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch attr(n, "id") {
	case "ASIN", "productTitle", "landingImage", "imgBlkFront", "availability", "availability-feature",
		"productDetails_techSpec_section_1", "productDetails_detailBullets_sections1",
		"productDescription", "bylineInfo", "feature-bullets", "priceblock_dealprice":
		return true
	default:
		return n.Data == "aside"
	}
}

func detailOffer(doc *html.Node, site, asin string) (float64, string) {
	var body, root *html.Node
	var identity bool
	for node := range doc.Descendants() {
		if node.Data == "body" {
			body = node
		}
		switch id := attr(node, "id"); id {
		case "ASIN":
			if identity || node.Data != "input" || attr(node, "value") != asin || !matchesDetailASIN(node, asin) ||
				!offerAttrs(node, "id", "value", "name", "type", "data-asin", "data-csa-c-asin") {
				return 0, ""
			}
			identity = true
		case "corePriceDisplay_desktop_feature_div", "corePrice_feature_div", "apex_desktop", "priceblock_ourprice":
			if node.Type != html.ElementNode || node.Namespace != "" ||
				(node.Data != "div" && !(node.Data == "span" && id == "priceblock_ourprice")) {
				return 0, ""
			}
			// A single nested primary region is one offer, not two. Never
			// discard a sibling condition to descend into its price.
			if root != nil && (attr(root, "id") != "apex_desktop" || node.Parent != root || len(searchContent(root)) != 1) {
				return 0, ""
			}
			if !productRegion(node, asin) {
				return 0, ""
			}
			root = node
		}
	}
	if !identity {
		return 0, ""
	}
	if root == nil {
		return detailPrice(directDetailPrice(body, asin), site)
	}
	if !standaloneDetailRegion(root) {
		return 0, ""
	}
	unit, ok := detailUnit(doc, asin)
	if !ok {
		return 0, ""
	}
	if attr(root, "id") == "priceblock_ourprice" && root.Data == "span" && plainSearchText(root) != "" {
		return detailAmount(plainSearchText(root), site)
	}
	var price *html.Node
	for _, child := range searchContent(root) {
		if crossedOutSearchPrice(child) || hasClass(child, "pricePerUnit") || hasClass(child, "a-price-per-unit") {
			continue
		}
		if child.Data == "a" {
			// The link, local ASIN and unit must agree. A different offer
			// does not become a candidate just because it appears first.
			id := attr(child, "data-asin")
			if id == "" || attr(child, "href") != "/dp/"+id || !offerAttrs(child, "data-asin", "href") {
				return 0, ""
			}
			parts := searchContent(child)
			if unit == "" || len(parts) != 2 || parts[0].Type != html.TextNode {
				return 0, ""
			}
			if id != asin || strings.TrimSpace(parts[0].Data) != unit {
				continue
			}
			child = parts[1]
		}
		if price != nil {
			return 0, ""
		}
		price = child
	}
	return detailPrice(price, site)
}

func detailPrice(price *html.Node, site string) (float64, string) {
	if price == nil || price.Data != "span" || !offerAttrs(price, "class", "data-a-size", "data-a-color") {
		return 0, ""
	}
	if class := attr(price, "class"); class != "a-price" && class != "a-price priceToPay" {
		return 0, ""
	}
	size, color := attr(price, "data-a-size"), attr(price, "data-a-color")
	if (size != "" || color != "") && (size != "xl" || color != "base") {
		return 0, ""
	}
	label := searchContent(price)
	if len(label) == 0 || len(label) > 2 || label[0].Data != "span" ||
		attr(label[0], "class") != "a-offscreen" || !offerAttrs(label[0], "class") {
		return 0, ""
	}
	amount, code := detailAmount(strings.Join(strings.Fields(plainSearchText(label[0])), " "), site)
	if len(label) == 2 {
		// Reuse the USD visual/accessibility check only inside this price.
		// The enclosing detail region and offer were already verified above.
		visual := label[1]
		if code != "USD" || visual.Data != "span" || attr(visual, "aria-hidden") != "true" || !offerAttrs(visual, "aria-hidden") ||
			!clearSearchPriceContext(price, price, label[0], amount) {
			return 0, ""
		}
		for n := range visual.Descendants() {
			if n.Type == html.ElementNode && (n.Data != "span" || !offerAttrs(n, "class")) {
				return 0, ""
			}
		}
	}
	return amount, code
}

// Unknown attributes could encode a qualifier, visibility or a second identity.
func offerAttrs(node *html.Node, allowed ...string) bool {
	for _, a := range node.Attr {
		if !slices.Contains(allowed, a.Key) || a.Val == "" {
			return false
		}
	}
	return true
}
