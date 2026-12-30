package main

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"time"

	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	fx "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/automaticfx"
)

// The weekly FX owner appends its observation last. Replay the complete input
// against the previous revision so a valid rate cannot mask an unrelated edit.
func validFX(before, after d.Revision) bool {
	old, next := before.Payload.PlatformPrices, after.Payload.PlatformPrices
	if old == nil || next == nil || len(next.FX) == 0 {
		return false
	}
	added := next.FX[len(next.FX)-1]
	at := added.EffectiveFrom
	if added.Currency != "USD" || at.IsZero() || after.PublishedAt.Before(at.Truncate(time.Microsecond)) || !after.PublishedAt.Before(at.Add(30*time.Second)) {
		return false
	}
	// The worker defers publication until the current weekly window ends.
	for _, rate := range old.FX {
		if rate.Currency == "USD" && !at.Before(rate.EffectiveFrom) && at.Before(rate.EffectiveUntil) && rate.EffectiveUntil.Sub(rate.EffectiveFrom) == 7*24*time.Hour {
			return false
		}
	}
	in, changed, err := fx.PrepareWeeklyPublication(before.ID, *old, fx.Observation{
		Date: added.RateDate, CNYMicrosPerUSD: added.CNYMicrosPerCurrencyUnit,
	}, at)
	if err != nil || !changed {
		return false
	}
	attempt, err := strconv.ParseUint(after.Key[strings.LastIndexByte(after.Key, ':')+1:], 10, 32)
	if err != nil {
		return false
	}
	if _, err := fx.InspectPublication(context.Background(), fxReceipt{after}, added.RateDate, uint32(attempt), in); err != nil {
		return false
	}
	rebuilt, err := d.FreezePlatformPrices(in, after.ID, old, after.PublishedAt)
	return err == nil && reflect.DeepEqual(old.Automatic, rebuilt.Automatic) &&
		reflect.DeepEqual(after.Payload, d.Payload{PlatformPrices: &rebuilt})
}

// InspectPublication verifies the actor, canonical attempt key and deadline
// fingerprint. Its owner interface also requires Publish, which is disabled.
type fxReceipt struct{ revision d.Revision }

func (r fxReceipt) Receipt(context.Context, d.Scope, string) (d.Revision, error) {
	return r.revision, nil
}

func (fxReceipt) Publish(context.Context, string, string, d.PlatformPricesInput, time.Time) (d.Revision, error) {
	return d.Revision{}, d.ErrUnavailable
}
