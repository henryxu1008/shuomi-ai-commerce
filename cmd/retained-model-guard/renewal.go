package main

import (
	"reflect"
	"slices"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	preset "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// RefreshEnterprisePrices publishes one existing automatic row at a time,
// moving it to the end. Replay it from the old, validated book. Never carry
// over proposed prices, qualifications, links or immutable version strings.
func validRenewal(before, after d.Revision, ancestors []string) bool {
	old, next := before.Payload.PlatformPrices, after.Payload.PlatformPrices
	if after.ActorID != "platform-official-text-prices" || old == nil || next == nil || len(next.Automatic) == 0 || len(next.Automatic) != len(old.Automatic) || len(next.Prices) != len(old.Prices) {
		return false
	}
	target := next.Automatic[len(next.Automatic)-1]
	same := func(a d.AutomaticTextPrice) bool {
		return a.ConnectionID == target.ConnectionID && a.Model == target.Model
	}
	i := slices.IndexFunc(old.Automatic, same)
	if i < 0 {
		return false
	}
	a := old.Automatic[i]
	in := d.PlatformPricesInput{ExpectedRevision: before.ID, Prices: slices.Clone(old.Prices), FX: slices.Clone(old.FX)}
	for i := range in.Prices {
		in.Prices[i].Version = ""
	}
	for i := range in.FX {
		in.FX[i].Version = ""
	}
	var last, expires, observed, until time.Time
	index := -1
	if a.Draft != nil {
		if target.Draft == nil {
			return false
		}
		estimate := *a.Draft
		last, expires = estimate.VerifiedAt, estimate.EffectiveUntil
		observed, until = target.Draft.VerifiedAt, target.Draft.EffectiveUntil
		estimate.VerifiedAt, estimate.EffectiveUntil = observed, until
		a.Draft = &estimate
	} else {
		index = renewalPriceIndex(old.Prices, a)
		if index < 0 {
			return false
		}
		p := &in.Prices[index]
		if (a.OpenAIProtocol != "" || a.PresetProtocol != "" || p.Channel == preset.PlatformBailianTextSetup) && target.MaxInput < 16384 {
			return false
		}
		last, expires = p.VerifiedAt, p.EffectiveUntil
		observed, until = next.Prices[index].VerifiedAt, next.Prices[index].EffectiveUntil
		p.VerifiedAt, p.EffectiveFrom, p.EffectiveUntil = observed, observed, until
	}
	now := after.PublishedAt
	if observed.Before(last) || observed.After(now) || !now.Before(observed.Add(time.Minute)) || !now.Before(until) || until.After(observed.Add(7*24*time.Hour)) {
		return false
	}
	// A capacity correction does not prove a shorter source validity.
	if until.Before(expires) || (a.MaxInput == target.MaxInput && (expires.Sub(now) >= 48*time.Hour || until.Equal(expires))) {
		return false
	}
	// All rows in a refresh pass use the head at the start of the pass.
	command := a.Model + observed.Add(time.Minute).UTC().Format(time.RFC3339Nano)
	if !slices.ContainsFunc(ancestors, func(id string) bool {
		return after.Key == ai.ScopedCommandID("auto-rate-", "refresh-text-rate", a.ConnectionID, id, command)
	}) {
		return false
	}
	a.SourceDigest, a.MaxInput = target.SourceDigest, target.MaxInput
	expected, err := d.FreezePlatformPrices(in, after.ID, old, now)
	if err != nil {
		return false
	}
	if index >= 0 {
		a.PriceVersion = expected.Prices[index].Version
	}
	expected.Automatic = append(slices.DeleteFunc(expected.Automatic, same), a)
	return reflect.DeepEqual(expected, *next)
}

// The writer rejects even disjoint historical rows sharing an ID or target.
func renewalPriceIndex(prices []d.PublishedModelPrice, a d.AutomaticTextPrice) int {
	i := slices.IndexFunc(prices, func(p d.PublishedModelPrice) bool {
		return p.ID == a.PriceID && p.Version == a.PriceVersion && p.Model == a.Model && p.PlatformConnectionID == a.ConnectionID
	})
	if i < 0 {
		return -1
	}
	for j, p := range prices {
		if j != i && (p.ID == a.PriceID || (p.PlatformConnectionID == a.ConnectionID && p.Model == a.Model && p.Channel == prices[i].Channel)) {
			return -1
		}
	}
	return i
}
