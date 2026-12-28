package fulfillmentapp

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	f "github.com/henryxu1008/shuomi-ai-commerce/internal/fulfillment"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	sf "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/fulfillment"
	"github.com/stretchr/testify/require"
)

type executionMerchant struct {
	fakeMerchant
	sends          int
	sendErr        error
	build          func(sf.Source) error
	changedBinding bool
}

func (m *executionMerchant) BindingDigest() string {
	if m.changedBinding {
		return "replacement"
	}
	return m.fakeMerchant.BindingDigest()
}
func (m *executionMerchant) Options(context.Context, sf.Source, sf.Selection) (sf.ShippingOptions, error) {
	return sf.ShippingOptions{}, nil
}
func (m *executionMerchant) Build(_ context.Context, s sf.Source, _ sf.Delivery, selection sf.Selection) (sf.Plan, error) {
	if m.build != nil {
		if err := m.build(s); err != nil {
			return sf.Plan{}, err
		}
	}
	return sf.Plan{Purpose: selection.Purpose, Body: json.RawMessage(`{"orderNo":"original","handleType":2}`)}, nil
}
func (m *executionMerchant) Send(ctx context.Context, p sf.Plan) (sf.MutationResult, error) {
	if err := m.Check(ctx); err != nil {
		return sf.MutationResult{}, err
	}
	m.sends++
	return sf.MutationResult{Result: map[string]any{}}, m.sendErr
}

type executionERP struct {
	mu             sync.Mutex
	original       Loaded
	onClaim        func()
	claimResponse  func(f.Receipt) (json.RawMessage, error)
	delivery       sf.Delivery
	recorded       *f.Command
	resultResponse func(f.Receipt) (json.RawMessage, error)
	commands       []string
	loseMarker     bool
	invalidMarker  bool
	onMarker       func()
}

func (e *executionERP) Execute(_ context.Context, c f.Command) (json.RawMessage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.commands = append(e.commands, c.Command)
	switch c.Command {
	case "load_operation":
		return json.Marshal(e.original)
	case "delivery_details":
		return json.Marshal(e.delivery)
	case "confirm":
		e.original.Stage = "CONFIRMED"
	case "claim":
		if e.original.Stage != "CONFIRMED" {
			return nil, f.ErrConflict
		}
		e.original.Stage = "CLAIMED"
		if e.onClaim != nil {
			e.onClaim()
		}
		if e.claimResponse != nil {
			return e.claimResponse(e.original.Receipt)
		}
	case "mark_dispatching":
		if e.original.Stage != "CLAIMED" {
			return nil, f.ErrConflict
		}
		e.original.Stage = "DISPATCHING"
		if e.onMarker != nil {
			e.onMarker()
		}
		if e.invalidMarker {
			return json.RawMessage(`{}`), nil
		}
		if e.loseMarker {
			return nil, f.ErrUnknown
		}
	case "record_result":
		e.recorded = &c
		var p struct {
			Operation, Stage string
			Result           json.RawMessage
		}
		if json.Unmarshal(c.Payload, &p) != nil || p.Operation != e.original.Operation || e.original.Stage != "DISPATCHING" {
			return nil, f.ErrConflict
		}
		e.original.Stage, e.original.Result = p.Stage, p.Result
		if e.resultResponse != nil {
			return e.resultResponse(e.original.Receipt)
		}
	default:
		return nil, f.ErrInvalid
	}
	return json.Marshal(e.original.Receipt)
}

func executionFixture() (*Service, *executionERP, *executionMerchant) {
	source := sf.Source{Kind: "consumer_order", ID: "original", Market: "shein-us", Type: 1, StockMode: 3, Status: 1, PrintStatus: 1, SelectedLogistics: 2, Logistics: []int{2}, Deadline: time.Now().Add(time.Hour), Lines: []sf.Line{{ID: "123", SKU: "sku", Quantity: 1, GoodsStatus: 1, ExchangeTag: 1}}}
	merchant := &executionMerchant{fakeMerchant: fakeMerchant{source: source}}
	selection := sf.Selection{Purpose: "accept_address", Demand: "native-demand"}
	plan, _ := merchant.Build(context.Background(), source, sf.Delivery{}, selection)
	original := Loaded{Receipt: f.Receipt{Operation: "a182d2e0-6f91-4e71-8b7f-5df25b75fb11", Stage: "CONFIRMED", Target: "native-demand"}, Actor: "actor", Member: "member", Binding: merchant.BindingDigest(), Input: Prepared{Purpose: selection.Purpose, Demand: selection.Demand, Selection: selection, Data: plan.Body, Version: preparedVersion(source, sf.Delivery{}, selection, plan)}}
	original.Revision = original.Input.Version
	original.Source.Store, original.Source.Kind, original.Source.ID, original.Source.Organization = "store", "consumer_order", "original", "org"
	erp := &executionERP{original: original}
	service := &Service{ERPs: map[string]f.ERP{"org": erp}, Aliases: map[string]string{"org": "site"}, Open: func(context.Context, storecenter.FulfillmentSubject, string, string) (Merchant, error) {
		return merchant, nil
	}}
	return service, erp, merchant
}
func TestLostDispatchMarkerNeverSendsProviderRequest(t *testing.T) {
	service, erp, merchant := executionFixture()
	erp.loseMarker = true
	if err := service.Run(context.Background(), "site", "org", erp.original.Operation); err != f.ErrUnknown {
		t.Fatal(err)
	}
	if merchant.sends != 0 {
		t.Fatal("provider sent after marker response loss")
	}
	require.Nil(t, erp.recorded)
	require.Equal(t, "DISPATCHING", erp.original.Stage)
}
func TestPermissionDriftAfterMarkerPreservesUnknownAndNoDisclosure(t *testing.T) {
	service, erp, merchant := executionFixture()
	erp.onMarker = func() { merchant.denied = true }
	if err := service.Run(context.Background(), "site", "org", erp.original.Operation); err != nil {
		t.Fatal(err)
	}
	if merchant.sends != 0 || erp.original.Stage != "UNKNOWN" {
		t.Fatal("revocation disclosed private address", merchant.sends, erp.original.Stage)
	}
}
func TestOriginalCompletedEffectIsNeverResent(t *testing.T) {
	service, erp, merchant := executionFixture()
	for i := 0; i < 2; i++ {
		if err := service.Run(context.Background(), "site", "org", erp.original.Operation); err != nil {
			t.Fatal(err)
		}
	}
	if merchant.sends != 1 || erp.original.Stage != "SUCCEEDED" {
		t.Fatal(merchant.sends, erp.original.Stage)
	}
}

func TestMalformedDispatchMarkerNeverAuthorizesProviderSend(t *testing.T) {
	service, erp, merchant := executionFixture()
	erp.invalidMarker = true
	if err := service.Run(context.Background(), "site", "org", erp.original.Operation); err != f.ErrUnknown || merchant.sends != 0 {
		t.Fatal("invalid marker authorized send", err, merchant.sends)
	}
	require.Nil(t, erp.recorded)
}
func TestOriginalDeadlineExpiringAfterMarkerStopsProviderSend(t *testing.T) {
	service, erp, merchant := executionFixture()
	merchant.source.Deadline = time.Now().Add(200 * time.Millisecond)
	plan, _ := merchant.Build(context.Background(), merchant.source, sf.Delivery{}, erp.original.Input.Selection)
	erp.original.Input.Version = preparedVersion(merchant.source, sf.Delivery{}, erp.original.Input.Selection, plan)
	erp.original.Revision = erp.original.Input.Version
	marked := false
	erp.onMarker = func() { marked = true; time.Sleep(250 * time.Millisecond) }
	err := service.Run(context.Background(), "site", "org", erp.original.Operation)
	if !marked || err != f.ErrConflict || merchant.sends != 0 {
		t.Fatal("expired original deadline authorized a provider send", marked, err, merchant.sends)
	}
	assertPreflightReceipt(t, erp)
}

func assertPreflightReceipt(t *testing.T, erp *executionERP) {
	t.Helper()
	require.Equal(t, "DEFINITIVE_NO_EFFECT", erp.original.Stage)
	require.NotNil(t, erp.recorded)
	require.Equal(t, erp.original.Binding, erp.recorded.Binding)
	require.Equal(t, erp.original.Actor, erp.recorded.Actor)
	require.Equal(t, erp.original.Member, erp.recorded.Member)
	require.Equal(t, erp.original.Source.Organization, erp.recorded.Organization)
	require.JSONEq(t, `{"operation":"`+erp.original.Operation+`","stage":"DEFINITIVE_NO_EFFECT","result":{"reason":"preflight_stopped_before_send"}}`, string(erp.recorded.Payload))
}

func TestFulfillmentBuildCrossesDeadline(t *testing.T) {
	for _, phase := range []string{"before claim", "before send"} {
		t.Run(phase, func(t *testing.T) {
			service, erp, merchant := executionFixture()
			merchant.source.Deadline = time.Now().Add(150 * time.Millisecond)
			plan, _ := merchant.Build(t.Context(), merchant.source, sf.Delivery{}, erp.original.Input.Selection)
			erp.original.Input.Version = preparedVersion(merchant.source, sf.Delivery{}, erp.original.Input.Selection, plan)
			erp.original.Revision = erp.original.Input.Version
			block := func(s sf.Source) error { time.Sleep(time.Until(s.Deadline)); return nil }
			if phase == "before claim" {
				merchant.build = block
			} else {
				erp.onMarker = func() { merchant.build = block }
			}
			require.ErrorIs(t, service.Run(t.Context(), "site", "org", erp.original.Operation), f.ErrConflict)
			require.Zero(t, merchant.sends)
			if phase == "before claim" {
				require.Equal(t, "CONFIRMED", erp.original.Stage)
				require.NotContains(t, erp.commands, "claim")
			} else {
				assertPreflightReceipt(t, erp)
			}
		})
	}
}

func TestStoppedPreflightIsRecordedOnlyByTheCurrentDispatcher(t *testing.T) {
	for _, cause := range []string{"order changed", "source unavailable", "plan rejected", "delivery changed", "lost result", "wrong result", "extra result data"} {
		t.Run(cause, func(t *testing.T) {
			service, erp, merchant := executionFixture()
			id := erp.original.Operation
			if cause == "delivery changed" {
				prepareDelivery(t, erp, merchant, "consumer_tracking")
			}
			erp.onMarker = func() {
				switch cause {
				case "source unavailable":
					merchant.sourceErr = f.ErrUnavailable
				case "plan rejected":
					merchant.build = func(sf.Source) error { return f.ErrInvalid }
				case "delivery changed":
					erp.delivery.PackageID = "other"
				default:
					merchant.source.Lines[0].Quantity++
				}
			}
			if cause == "lost result" || cause == "wrong result" || cause == "extra result data" {
				erp.resultResponse = func(r f.Receipt) (json.RawMessage, error) {
					if cause == "lost result" {
						return nil, f.ErrUnknown
					}
					r.Result = json.RawMessage(`{"reason":"other"}`)
					if cause == "extra result data" {
						r.Result = json.RawMessage(`{"reason":"preflight_stopped_before_send","extra":1}`)
					}
					return json.Marshal(r)
				}
			}
			err := service.Run(t.Context(), "site", "org", id)
			require.Error(t, err)
			if erp.resultResponse != nil {
				require.ErrorIs(t, err, f.ErrUnknown)
			}
			assertPreflightReceipt(t, erp)
			require.Zero(t, merchant.sends)
			// A replay sees only the durable original result, even if its first response was lost.
			before := len(erp.commands)
			require.NoError(t, service.Run(t.Context(), "site", "org", id))
			require.Equal(t, []string{"load_operation"}, erp.commands[before:])
			require.Zero(t, merchant.sends)
		})
	}
}

func TestStoppedPreflightCannotWriteWithStaleAuthority(t *testing.T) {
	for _, reason := range []string{"claim revoked", "execution revoked", "address revoked", "binding changed", "cancelled"} {
		t.Run(reason, func(t *testing.T) {
			service, erp, merchant := executionFixture()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if reason == "claim revoked" {
				erp.onClaim = func() { merchant.denied = true }
			}
			erp.onMarker = func() {
				merchant.sourceErr = f.ErrUnavailable
				switch reason {
				case "execution revoked":
					merchant.denied = true
				case "address revoked":
					service.Open = func(_ context.Context, subject storecenter.FulfillmentSubject, _, _ string) (Merchant, error) {
						if subject.Purpose == "fulfillment.address" {
							return nil, f.ErrForbidden
						}
						return merchant, nil
					}
				case "binding changed":
					merchant.changedBinding = true
				case "cancelled":
					cancel()
				}
			}
			require.Error(t, service.Run(ctx, "site", "org", erp.original.Operation))
			require.Zero(t, merchant.sends)
			require.Nil(t, erp.recorded)
			if reason == "claim revoked" {
				require.Equal(t, "CLAIMED", erp.original.Stage)
			} else {
				require.Equal(t, "DISPATCHING", erp.original.Stage)
			}
		})
	}
}

func TestLostProviderResultIsNeverClassifiedAsNotSent(t *testing.T) {
	s, e, m := executionFixture()
	m.sendErr = f.ErrUnknown
	for range 2 {
		require.NoError(t, s.Run(t.Context(), "site", "org", e.original.Operation))
	}
	require.Equal(t, 1, m.sends)
	require.Equal(t, "UNKNOWN", e.original.Stage)
	require.JSONEq(t, `{"reason":"provider_outcome_unproven"}`, string(e.original.Result))
}

// Both workers read CONFIRMED before either can race the ERP claim.
type simultaneousLoad struct {
	*executionERP
	ready sync.WaitGroup
}

func (e *simultaneousLoad) Execute(ctx context.Context, c f.Command) (json.RawMessage, error) {
	raw, err := e.executionERP.Execute(ctx, c)
	if c.Command == "load_operation" {
		e.ready.Done()
		e.ready.Wait()
	}
	return raw, err
}
func TestConcurrentFulfillmentWorkersUseOneDispatch(t *testing.T) {
	s, e, m := executionFixture()
	erp := &simultaneousLoad{executionERP: e}
	erp.ready.Add(2)
	s.ERPs["org"] = erp
	id := e.original.Operation
	workers := []*executionMerchant{{fakeMerchant: m.fakeMerchant}, {fakeMerchant: m.fakeMerchant}}
	errs := make(chan error, 2)
	for _, worker := range workers {
		local := *s
		local.Open = func(context.Context, storecenter.FulfillmentSubject, string, string) (Merchant, error) {
			return worker, nil
		}
		go func() { errs <- local.Run(t.Context(), "site", "org", id) }()
	}
	results := []error{<-errs, <-errs}
	require.Contains(t, results, nil)
	require.Contains(t, results, f.ErrConflict)
	require.Equal(t, 1, workers[0].sends+workers[1].sends)
	require.Equal(t, "SUCCEEDED", e.original.Stage)
	recorded := 0
	for _, c := range e.commands {
		if c == "record_result" {
			recorded++
		}
	}
	require.Equal(t, 1, recorded)
}

func TestDispatchRequiresConfirmedVersionAndThisWorkersClaim(t *testing.T) {
	for _, scenario := range []string{"wrong version", "lost claim", "another claim", "stale claim", "permission changed during build"} {
		t.Run(scenario, func(t *testing.T) {
			s, e, m := executionFixture()
			if scenario == "wrong version" {
				e.original.Revision = "different"
			}
			if scenario == "permission changed during build" {
				m.build = func(sf.Source) error { m.denied = true; return nil }
			}
			e.claimResponse = func(receipt f.Receipt) (json.RawMessage, error) {
				switch scenario {
				case "lost claim":
					return nil, f.ErrUnknown
				case "another claim":
					receipt.Operation = "another"
				case "stale claim":
					receipt.Revision = "previous"
				}
				return json.Marshal(receipt)
			}
			require.Error(t, s.Run(t.Context(), "site", "org", e.original.Operation))
			require.Zero(t, m.sends)
			require.Nil(t, e.recorded)
			require.NotContains(t, e.commands, "mark_dispatching")
			if scenario == "wrong version" || scenario == "permission changed during build" {
				require.NotContains(t, e.commands, "claim")
			} else {
				require.Equal(t, "CLAIMED", e.original.Stage)
				require.NoError(t, s.Run(t.Context(), "site", "org", e.original.Operation))
				require.Zero(t, m.sends)
			}
		})
	}
}

func prepareDelivery(t *testing.T, erp *executionERP, merchant *executionMerchant, purpose string) {
	t.Helper()
	erp.delivery = sf.Delivery{Name: "note", PackageID: "package"}
	sel := sf.Selection{Purpose: purpose, Delivery: erp.delivery.Name, Demand: erp.original.Target}
	plan, _ := merchant.Build(t.Context(), merchant.source, erp.delivery, sel)
	erp.original.Input = Prepared{Purpose: sel.Purpose, Demand: sel.Demand, Delivery: sel.Delivery, Selection: sel, Data: plan.Body, Version: preparedVersion(merchant.source, erp.delivery, sel, plan)}
	erp.original.Revision = erp.original.Input.Version
}

func TestDispatchReauthorizesEveryDeliveryRead(t *testing.T) {
	for _, purpose := range []string{"consumer_tracking", "supply_shipping"} {
		for _, when := range []string{"before claim", "after marker"} {
			t.Run(purpose+"/"+when, func(t *testing.T) {
				s, e, m := executionFixture()
				prepareDelivery(t, e, m, purpose)
				wantReads, stage := 0, "CONFIRMED"
				if when == "after marker" {
					wantReads, stage = 1, "DISPATCHING"
					e.onMarker = func() { m.denied = true }
				} else {
					m.denied = true
				}
				require.ErrorIs(t, s.Run(t.Context(), "site", "org", e.original.Operation), f.ErrForbidden)
				reads := 0
				for _, command := range e.commands {
					if command == "delivery_details" {
						reads++
					}
				}
				require.Equal(t, wantReads, reads, "delivery details were read outside the active grant")
				require.Equal(t, stage, e.original.Stage)
				require.Nil(t, e.recorded)
				require.Zero(t, m.sends)
			})
		}
	}
}

func TestConfirmRechecksAfterSourceAndPlan(t *testing.T) {
	for _, when := range []string{"after source", "after build"} {
		t.Run(when, func(t *testing.T) {
			s, e, m := executionFixture()
			e.original.Stage = "PREPARED"
			scope := f.Scope{OrganizationID: "org", ActorID: "actor", MemberID: "member"}
			payload, err := json.Marshal(map[string]string{"operation": e.original.Operation, "version": e.original.Revision})
			require.NoError(t, err)
			in := Input{Action: "confirm", Kind: e.original.Source.Kind, Store: e.original.Source.Store, SourceID: e.original.Source.ID, Payload: payload}
			command := f.Command{Command: in.Action, Payload: payload, Organization: scope.OrganizationID, Actor: scope.ActorID, Member: scope.MemberID, Binding: m.BindingDigest(), Store: in.Store, SourceKind: in.Kind, SourceID: in.SourceID}
			if when == "after source" {
				m.denied = true
			} else {
				m.build = func(sf.Source) error { m.denied = true; return nil }
			}
			_, err = s.platformCommand(t.Context(), scope, in, command, m, m.source)
			require.ErrorIs(t, err, f.ErrForbidden)
			if when == "after source" {
				require.Empty(t, e.commands)
			}
			require.Equal(t, "PREPARED", e.original.Stage)
			require.NotContains(t, e.commands, "confirm")
		})
	}
}
