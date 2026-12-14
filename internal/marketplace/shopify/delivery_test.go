package shopify

import (
	"slices"
	"testing"
)

func deliveryFixture() (Draft, DeliveryFacts, DeliveryDestination) {
	d := Draft{Currency: "USD", InitialInventory: &InitialInventory{Location: InventoryLocation{ID: "L2", Name: "Toronto"}}}
	f := DeliveryFacts{Version: "2026-10", ProductID: "P", RuleMarketID: "US", LocationID: "L2", LocationReady: true, MarketDriven: true,
		Profiles: []DeliveryProfile{{"A", 2}}, MerchantProfiles: []DeliveryProfile{{"A", 2}},
		Markets: []DeliveryMarket{{ID: "US", Name: "USA", Countries: []string{"US"}, Shipping: "enabled"}},
		Groups: []DeliveryGroup{
			{ID: "g1", Option: "Standard", Origins: []string{"L1"}, Rates: []DeliveryRate{{Currency: "USD", Price: "5", Min: "0"}}},
			{ID: "g2", Option: "Standard", Origins: []string{"L2"}, Collections: []string{"C"}, Rates: []DeliveryRate{{Currency: "USD", Price: "8", Min: "0"}}}},
		Collections: map[string]DeliveryCollection{"C": {ID: "C", Title: "Toronto", SourceID: "S", CanAdd: true, Revision: "1"}},
	}
	for i, qty := range []int{34, 33, 33} {
		sku := []string{"36-37", "38-39", "40-41"}[i]
		d.Variants = append(d.Variants, DraftVariant{SKU: sku})
		d.InitialInventory.Rows = append(d.InitialInventory.Rows, InventoryRow{SKU: sku, Quantity: qty})
		d.InventoryIDs = append(d.InventoryIDs, InventoryIdentity{"V" + sku, "I" + sku})
		f.Stock = append(f.Stock, DeliveryStock{Identity: d.InventoryIDs[i], SKU: sku, Available: &qty, Matches: true, Physical: true})
	}
	return d, f, DeliveryDestination{MarketID: "US", Country: "US"}
}
func TestDeliveryExplainsBlockedMembershipWithoutAlteringEvidence(t *testing.T) {
	d, f, to := deliveryFixture()
	c := f.Collections["C"]
	c.SourceID, c.CanAdd = "", false
	f.Collections["C"] = c
	original := CheckDelivery(d, f, to)
	c.AddRestriction = "collection_shared"
	f.Collections["C"] = c
	got := CheckDelivery(d, f, to)
	if got.Status != DeliveryBlocked || got.Reason != "collection_shared" || got.Repair != nil || got.Digest != original.Digest || got.Rows[1].Reason != "collection_missing" {
		t.Fatalf("missing diagnostic or changed evidence: %+v", got)
	}
	c.Member = true
	f.Collections["C"] = c
	if got := CheckDelivery(d, f, to); got.Status != DeliveryMatched || got.Reason != "" {
		t.Fatalf("cannot add is irrelevant to existing membership: %+v", got)
	}
}

func TestDeliveryPerVariantAndOrigin(t *testing.T) {
	d, f, to := deliveryFixture()
	got := CheckDelivery(d, f, to)
	if got.Status != DeliveryBlocked || got.Repair == nil || got.Repair.SourceID != "S" || len(got.Rows) != 3 {
		t.Fatalf("uncovered SKU %+v", got)
	}
	c := f.Collections["C"]
	c.Member = true
	c.Variants = []string{"V36-37"}
	f.Collections["C"] = c
	got = CheckDelivery(d, f, to)
	if got.Status != DeliveryBlocked || got.Rows[0].Status != DeliveryMatched || got.Rows[1].Status != DeliveryBlocked || got.Repair != nil || got.Reason != "collection_partial" {
		t.Fatalf("partial membership %+v", got)
	}
	c.Variants = nil
	f.Collections["C"] = c
	got = CheckDelivery(d, f, to)
	if got.Status != DeliveryMatched || got.Repair != nil || got.Digest == "" || got.Checkout != "not_tested" {
		t.Fatalf("full membership %+v", got)
	}
	for i, row := range got.Rows {
		if *row.Available != d.InitialInventory.Rows[i].Quantity || row.GroupID != "g2" {
			t.Fatal(row)
		}
	}
	f.Groups[1].Rates[0].Price = "8.50"
	if CheckDelivery(d, f, to).Digest == got.Digest {
		t.Fatal("changed price undetected")
	}
	f.Groups[1].Origins = []string{"L1"}
	if v := CheckDelivery(d, f, to); v.Status != DeliveryBlocked || v.Repair != nil {
		t.Fatal(v)
	}
}
func TestPublicationDeliveryProofUsesStableFacts(t *testing.T) {
	d, f, to := deliveryFixture()
	to.MarketID = "gid://shopify/Market/1"
	f.RuleMarketID, f.Markets[0].ID = to.MarketID, to.MarketID
	selected := f.Collections["C"]
	selected.Member, selected.CanAdd = true, false
	f.Collections["C"] = selected
	first := CheckDelivery(d, f, to)
	v1, v2 := first.Proof(), first.PublicationProof
	if !v1.Allows(1, first) || v2.Version != 2 || !v2.Allows(1, first) || v1.Digest == v2.Digest {
		t.Fatalf("expected distinct valid proof versions: v1=%+v v2=%+v", v1, v2)
	}

	selected.Revision = "refreshed-by-activation"
	f.Collections["C"] = selected
	fresh := CheckDelivery(d, f, to)
	if fresh.ObservedCollections["C"].Revision != selected.Revision || v1.Allows(1, fresh) || !v2.Allows(1, fresh) {
		t.Fatal("a fresh collection timestamp must still be observed and must not invalidate v2")
	}

	f.Groups[1].Rates[0].Price = "9"
	if changed := CheckDelivery(d, f, to); changed.Status != DeliveryMatched || v2.Allows(1, changed) {
		t.Fatal("a different rate must require a fresh proof even when delivery remains available")
	}
	f.Groups[1].Rates[0].Price = "8"
	selected.SourceID = "different-source"
	f.Collections["C"] = selected
	if v2.Allows(1, CheckDelivery(d, f, to)) {
		t.Fatal("a changed collection source cannot pass the original proof")
	}
	selected.SourceID, selected.Member = "S", false
	f.Collections["C"] = selected
	if blocked := CheckDelivery(d, f, to); blocked.PublicationProof != (DeliveryProof{}) || v2.Allows(1, blocked) {
		t.Fatal("an uncovered SKU cannot have a publication proof")
	}
}

func TestDeliveryDoesNotJoinDifferentGroups(t *testing.T) {
	d, f, to := deliveryFixture()
	f.Groups[1].Collections = nil
	f.RuleMarketID = "P"
	f.Markets[0].Shipping = "inherit"
	f.Markets[0].Parents = []string{"P"}
	f.Markets = append(f.Markets, DeliveryMarket{ID: "P", Name: "Parent", Shipping: "enabled"})
	f.Groups[1].Rates = []DeliveryRate{{"USD", "0", "70", ""}, {"USD", "8", "0", "69.99"}}
	if v := CheckDelivery(d, f, to); v.Status != DeliveryMatched {
		t.Fatal(v)
	}
	for name, mutate := range map[string]func(*DeliveryFacts){
		"multiple parents": func(f *DeliveryFacts) { f.Markets[0].Parents = []string{"P", "Q"} },
		"overlap": func(f *DeliveryFacts) {
			f.Markets = append(f.Markets, DeliveryMarket{ID: "other", Countries: []string{"US"}})
		},
		"gap":          func(f *DeliveryFacts) { f.Groups[1].Rates[1].Max = "69" },
		"currency":     func(f *DeliveryFacts) { f.Groups[1].Rates[0].Currency = "CAD" },
		"app":          func(f *DeliveryFacts) { f.Profiles = append(f.Profiles, DeliveryProfile{"B", 4}) },
		"missing":      func(f *DeliveryFacts) { f.MerchantProfiles = nil },
		"empty origin": func(f *DeliveryFacts) { f.Groups[1].Origins = nil },
		"legacy":       func(f *DeliveryFacts) { f.MarketDriven = false },
		"partial":      func(f *DeliveryFacts) { f.Stock = f.Stock[:2] },
		"version":      func(f *DeliveryFacts) { f.Version = "2027-01" },
		"id":           func(f *DeliveryFacts) { f.Stock[0].Identity.ItemID = "another" },
	} {
		t.Run(name, func(t *testing.T) {
			copy := f
			copy.Groups = slices.Clone(f.Groups)
			copy.Groups[1].Rates = slices.Clone(f.Groups[1].Rates)
			copy.Markets = slices.Clone(f.Markets)
			copy.Stock = slices.Clone(f.Stock)
			mutate(&copy)
			if v := CheckDelivery(d, copy, to); v.Status != DeliveryUnknown || v.Repair != nil {
				t.Fatal(v)
			}
		})
	}
	zero := 0
	f.Stock[1].Available = &zero
	f.Stock[1].Matches = false
	if got := CheckDelivery(d, f, to); got.Status != DeliveryBlocked || got.Repair != nil || got.Rows[1].Reason != "no_stock" {
		t.Fatal(got)
	}
}

func TestDeliveryStockUsesSKUNoPosition(t *testing.T) {
	d, f, to := deliveryFixture()
	slices.Reverse(d.InitialInventory.Rows)
	got := CheckDelivery(d, f, to)
	if got.Repair == nil {
		t.Fatal(got)
	}
	d.InitialInventory.Rows[2].Quantity--
	if changed := CheckDelivery(d, f, to); changed.Repair != nil || changed.Rows[0].Reason != "stock_changed" {
		t.Fatal(changed)
	}
}
