# Walmart Marketplace

Owns Walmart-specific listing and marketplace rules. Current product models and pricing/status values are in `products.go`, listing feeds and payload shaping in `feed.go`, image rules in `images.go` and completion rules in `completion_rules.go`.

External Walmart API clients and wire contracts belong to [Integration](../../integration/walmart/README.md). The current root Go package is the business owner; do not pre-create separate API, model, publishing or workspace packages for it.
