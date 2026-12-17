// Package legacypod provides a read-only evidence query. Its positive result
// cannot authorize a Shopify draft or enable an external send.
package legacypod

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"regexp"
	"strings"
	"time"
)

type Finding string

const (
	Unresolved           Finding = "unresolved"
	ExistingEffect       Finding = "existing_effect"
	ClearInCurrentSchema Finding = "clear_in_current_schema"
)

var ErrUnresolved = errors.New("current POD Shopify history could not be verified")
var stableMerchant = regexp.MustCompile(`^[1-9][0-9]{0,30}$`)
var stableShop = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

//go:embed shopify_history.sql
var historySQL string

// AssessShopifyHistory uses one bounded, read-only snapshot and returns no
// actor, legacy alias, or historical IDs. A missing or incompatible schema,
// database errors, or ambiguous scope are never an absence result. This
// function has no proof about unimported/manual/vendor listings or storage
// from former deployments; it must not be used as a dispatch permit.
func AssessShopifyHistory(ctx context.Context, db *sql.DB, org, merchant, finished, shopKey string) (Finding, error) {
	if ctx == nil || db == nil || org == "" || org != strings.TrimSpace(org) || len(org) > 128 ||
		!stableMerchant.MatchString(merchant) || !stableMerchant.MatchString(finished) ||
		!stableShop.MatchString(shopKey) || shopKey == "00000000-0000-0000-0000-000000000000" {
		return Unresolved, ErrUnresolved
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return Unresolved, ErrUnresolved
	}
	defer tx.Rollback()
	var out Finding
	if err = tx.QueryRowContext(ctx, historySQL, org, merchant, finished, shopKey).Scan(&out); err != nil {
		return Unresolved, ErrUnresolved
	}
	switch out {
	case Unresolved, ExistingEffect, ClearInCurrentSchema:
	default:
		return Unresolved, ErrUnresolved
	}
	if tx.Commit() != nil {
		return Unresolved, ErrUnresolved
	}
	return out, nil
}
