package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

func TestGoalImageChoosesOnlyTheActualSingleMainTask(t *testing.T) {
	p := agentconfig.SetTemplate{Carousel: []agentconfig.ContentTask{{ID: "other", Purpose: "purchase_reason"}, {ID: "main", Purpose: "product_identity"}}}
	if goalImageMainTask(&p) != "main" {
		t.Fatal()
	}
	p.Carousel = append(p.Carousel, p.Carousel[1])
	if goalImageMainTask(&p) != "" {
		t.Fatal("ambiguous main")
	}
}
func TestGoalImageKeepsOriginalApprovalReceipts(t *testing.T) {
	inv := asset.ImageSetInventory{ApprovalActionID: "old", Assets: []asset.ApprovedAsset{{ID: "detail", Role: asset.RoleGallery, Presentation: &asset.ImagePresentation{Group: "detail", Order: 1}}}}
	pick := asset.ImageSetChoice{Kind: "generated", SlotID: "main", Presentation: asset.ImagePresentation{Group: "carousel", Order: 1}}
	picks, err := goalImageChoices(inv, pick)
	if err != nil || len(picks) != 2 || picks[1].AssetID != "detail" || picks[1].ApprovalActionID != "old" || picks[1].Kind != "approved" {
		t.Fatal(picks, err)
	}
	inv.Assets[0].Role = asset.RoleMain
	if _, err = goalImageChoices(inv, pick); err == nil {
		t.Fatal("cannot replace an existing main")
	}
}

func TestGoalImagePreservesIndependentColorAndDetailOrders(t *testing.T) {
	p := func(g string, n int, c string) *asset.ImagePresentation {
		return &asset.ImagePresentation{Group: g, Order: n, Color: c}
	}
	inv := asset.ImageSetInventory{ApprovalActionID: "old", Assets: []asset.ApprovedAsset{{ID: "unknown"}, {ID: "red", Presentation: p("carousel", 1, "red")}, {ID: "d", Presentation: p("detail", 1, "")}, {ID: "ordinary", Presentation: p("carousel", 1, "")}}}
	choices, e := goalImageChoices(inv, asset.ImageSetChoice{Kind: "generated", Presentation: *p("carousel", 1, "")})
	if e != nil || choices[1].Presentation.Order != 3 || choices[2].Presentation.Order != 1 || choices[3].Presentation.Order != 1 || choices[4].Presentation.Order != 2 {
		t.Fatal(choices, e)
	}
}
