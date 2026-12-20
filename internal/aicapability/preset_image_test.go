package aicapability

import "testing"

func TestPresetImageCharge(t *testing.T) {
	p := PresetImage{Provider: "openrouter", Model: "vendor/image", Ability: "editing", Variant: "router-1k", Route: "up|UP", Rates: OfficialModelRates{OutputImagePerItem: 42000}, Bound: BillableModelUsage{MappingVersion: PresetImageItemsV1, Complete: true, OutputImageItems: 1}}
	if !p.Valid() {
		t.Fatal("valid rate rejected")
	}
	if x, ok := p.Cost(p.Bound); !ok || x != 42000 {
		t.Fatal(x)
	}
	if p.Deliverable(p.Bound) {
		t.Fatal("a quote is not proof of a direct charge")
	}
	u := p.Bound
	u.ImageCostMicros = 123000
	if x, ok := p.Cost(u); !ok || x != 123000 {
		t.Fatal(x)
	}
	u.InputText = 1
	if _, ok := p.Cost(u); ok {
		t.Fatal("mixed receipt")
	}
	p.Route = ""
	if p.Valid() {
		t.Fatal("no upstream")
	}
	p = PresetImage{Provider: "minimax", Model: "example-image", Ability: "generation", Variant: "minimax-h3-v1", Rates: OfficialModelRates{InputText: 15000000, InputImage: 10000000, OutputImage: 25000000}, Bound: BillableModelUsage{MappingVersion: PresetImageTokensV1, Complete: true, InputText: 4096, OutputImage: 5000}}
	if c, ok := p.Cost(p.Bound); !ok || c != 186440 {
		t.Fatal(c)
	}
	u = p.Bound
	u.Complete = false
	if _, ok := p.Cost(u); ok {
		t.Fatal("incomplete")
	}
}
