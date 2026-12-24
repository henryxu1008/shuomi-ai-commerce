package commercialbilling

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercial/billing"
	billinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/commercial/billing/httpapi"
	moneystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/money"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/money"

	"github.com/gin-gonic/gin"
)

func reviewTopUp(t *testing.T, channel billing.PaymentProvider) (*Repository, *billing.Service, *moneystore.Repository, *topUpTestProvider, billing.TopUpPaymentAttempt) {
	t.Helper()
	r := commercialRepository(t)
	connection, err := r.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	// SQLite shared-cache table locks do not model PostgreSQL row locking.
	// Serialize fixture connections while channel workers remain independent;
	// the PostgreSQL tests cover concurrent production transactions.
	connection.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = connection.Close() })
	if err := moneystore.AutoMigrate(r.db); err != nil {
		t.Fatal(err)
	}
	wallet, _ := moneystore.New(r.db)
	s, _ := billing.NewService(r, r, r, r, wallet, nil)
	p := &topUpTestProvider{merchant: topUpMerchant(channel)}
	var ali, wx billing.TopUpProviderPort
	if channel == billing.PaymentAlipay {
		ali = p
	} else {
		wx = p
	}
	if err := s.EnableWalletTopUps(r, wallet, ali, wx, billing.TopUpAmountPolicy{MinMinor: 100, MaxMinor: 10000, QuickAmounts: []int64{10000}, PaymentWindow: 10 * time.Minute}, topUpTestProtection{}, &topUpTestAuthorizer{}); err != nil {
		t.Fatal(err)
	}
	order, err := s.CreateWalletTopUpOrder(context.Background(), billing.CreateWalletTopUpOrderRequest{OrganizationID: "org-1", ActorID: "admin-1", Provider: channel, Currency: "CNY", AmountMinor: 10000, IdempotencyKey: "review"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.ReadTopUpAttempt(context.Background(), "org-1", order.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	return r, s, wallet, p, a
}

func TestTopUpDetailHTTPContainsPaymentAttempt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, channel := range []billing.PaymentProvider{billing.PaymentAlipay, billing.PaymentWeChat} {
		t.Run(string(channel), func(t *testing.T) {
			_, s, _, _, a := reviewTopUp(t, channel)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			r := httptest.NewRequest("GET", "/api/v1/commercial/orders/"+a.OrderID, nil)
			c.Request = r.WithContext(authidentity.WithAuthenticatedIdentity(r.Context(), authidentity.AuthenticatedIdentity{UserID: a.ActorID, TenantID: a.OrganizationID, EffectiveOrganizationID: a.OrganizationID}))
			c.Params = gin.Params{{Key: "order_id", Value: a.OrderID}}
			billinghttp.NewHandler(s).Order(c)
			var response struct {
				TopUp *struct {
					Provider  billing.PaymentProvider `json:"provider"`
					AttemptID string                  `json:"attempt_id"`
					Phase     billing.TopUpPhase      `json:"phase"`
				} `json:"top_up"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != 200 || response.TopUp == nil || response.TopUp.Provider != channel || response.TopUp.AttemptID != a.AttemptID || response.TopUp.Phase != billing.TopUpCreated {
				t.Fatalf("payment detail missing: %d %s (%v)", w.Code, w.Body.String(), err)
			}
		})
	}
}

func TestTopUpNormalRecoveryPreservesCheckout(t *testing.T) {
	for _, channel := range []billing.PaymentProvider{billing.PaymentAlipay, billing.PaymentWeChat} {
		t.Run(string(channel), func(t *testing.T) {
			r, s, _, p, a := reviewTopUp(t, channel)
			ctx := context.Background()
			if err := s.ReconcileTopUpOrder(ctx, a.OrganizationID, a.OrderID); err != nil {
				t.Fatalf("created recovery: %v", err)
			}
			a, _ = r.ReadTopUpAttempt(ctx, a.OrganizationID, a.OrderID)
			if a.Phase != billing.TopUpCreated {
				t.Fatalf("created became %s", a.Phase)
			}
			if _, err := s.CheckoutTopUp(ctx, a.OrganizationID, a.ActorID, a.OrderID, a.Version-1); !errors.Is(err, billing.ErrConflict) || p.checkouts != 0 {
				t.Fatalf("stale first dispatch: err=%v calls=%d", err, p.checkouts)
			}
			first, err := s.CheckoutTopUp(ctx, a.OrganizationID, a.ActorID, a.OrderID, a.Version)
			if err != nil {
				t.Fatal(err)
			}
			pageAttempt, err := s.ReadTopUpAttempt(ctx, a.OrganizationID, a.OrderID)
			if err != nil {
				t.Fatal(err)
			}
			p.observation = billing.ProviderObservation{Merchant: a.Merchant, MerchantOrderID: a.MerchantOrderID, EventID: "unpaid", Kind: "PAYMENT", State: "UNPAID", Currency: "CNY", VerificationVersion: "v1"}
			if err = s.ReconcileTopUpOrder(ctx, a.OrganizationID, a.OrderID); err != nil {
				t.Fatalf("unpaid recovery: %v", err)
			}
			replayed, err := s.CheckoutTopUp(ctx, a.OrganizationID, a.ActorID, a.OrderID, pageAttempt.Version)
			if err != nil || first != replayed || p.checkouts != 1 {
				t.Fatalf("pending checkout lost: err=%v calls=%d", err, p.checkouts)
			}
			a, err = r.ReadTopUpAttempt(ctx, a.OrganizationID, a.OrderID)
			if err != nil || a.Phase != billing.TopUpAwaitingPayment || a.Version <= pageAttempt.Version {
				t.Fatalf("expected recovery to advance the version: phase=%s version=%d err=%v", a.Phase, a.Version, err)
			}
			closeRequestedAt := time.Now().UTC()
			a.CloseRequestedAt = &closeRequestedAt
			if _, err := r.SaveTopUpAttempt(ctx, a); err != nil {
				t.Fatalf("persist close intent: %v", err)
			}
			if _, err := s.CheckoutTopUp(ctx, a.OrganizationID, a.ActorID, a.OrderID, pageAttempt.Version); !errors.Is(err, billing.ErrReconciliationRequired) || p.checkouts != 1 {
				t.Fatalf("checkout after close intent: err=%v calls=%d", err, p.checkouts)
			}
		})
	}
}

func TestCorruptTopUpDoesNotBlockDuePaymentRecovery(t *testing.T) {
	r, s, _, _, good := reviewTopUp(t, billing.PaymentAlipay)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	bad, err := r.CreateTopUpAttempt(ctx, billing.CreateWalletTopUpOrderRequest{
		OrganizationID: good.OrganizationID, ActorID: good.ActorID, Provider: good.Merchant.Provider,
		Currency: good.Currency, AmountMinor: good.AmountMinor, IdempotencyKey: "corrupt",
	}, good.Merchant, now.Add(-time.Minute), now.Add(9*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("invalid JSON")
	if err := r.db.Model(&topUpAttemptRow{}).Where("order_id = ?", bad.OrderID).Update("payload", payload).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.RecordVerifiedPaymentObservation(ctx, billing.ProviderObservation{
		Merchant: good.Merchant, MerchantOrderID: good.MerchantOrderID, EventID: "paid", Kind: "PAYMENT",
		State: "PAID", TradeID: "trade-1", Currency: good.Currency, AmountMinor: good.AmountMinor,
		OccurredAt: now, VerificationVersion: "v1",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReconcileRecoverableTopUps(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := r.ReadTopUpAttempt(ctx, good.OrganizationID, good.OrderID)
	if err != nil || got.Phase != billing.TopUpCompleted {
		t.Fatalf("due payment not recovered: phase=%s err=%v", got.Phase, err)
	}
	wallet, err := s.ReadWallet(ctx, good.OrganizationID)
	if err != nil || wallet.AvailableMinor != good.AmountMinor {
		t.Fatalf("only the valid payment should be credited: balance=%d err=%v", wallet.AvailableMinor, err)
	}
	var row topUpAttemptRow
	if err := r.db.Take(&row, "order_id = ?", bad.OrderID).Error; err != nil {
		t.Fatal(err)
	}
	if string(row.Payload) != string(payload) || row.Phase != string(bad.Phase) || row.Version != bad.Version || !row.NextCheckAt.After(now) {
		t.Fatalf("corrupt record not preserved and rescheduled: phase=%s version=%d next=%s", row.Phase, row.Version, row.NextCheckAt)
	}
}

type refundAdmissionRace struct {
	money.ProviderTopUpOwner
	reversal              money.OrganizationWalletReversal
	loseAdmissionResponse bool
}

func (m refundAdmissionRace) AdmitTopUpRefund(ctx context.Context, input money.TopUpRefundInput) (money.TopUpRefundHold, error) {
	if m.loseAdmissionResponse {
		h, err := m.ProviderTopUpOwner.AdmitTopUpRefund(ctx, input)
		if err != nil {
			return h, err
		}
		return h, errors.New("admission response lost")
	}
	if _, err := m.AcceptProviderTopUpReversal(ctx, m.reversal); err != nil {
		return money.TopUpRefundHold{}, err
	}
	return m.ProviderTopUpOwner.AdmitTopUpRefund(ctx, input)
}

func TestTopUpRefundAdmissionFailureReleasesOnlyNeverAdmittedHold(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "budget_changed", true: "unknown_admission"}[lost], func(t *testing.T) {
			r, s, wallet, p, a := reviewTopUp(t, billing.PaymentAlipay)
			ctx := context.Background()
			paid := billing.ProviderObservation{Merchant: a.Merchant, MerchantOrderID: a.MerchantOrderID, EventID: "paid", Kind: "PAYMENT", State: "PAID", TradeID: "trade-1", Currency: "CNY", AmountMinor: 10000, OccurredAt: time.Now().UTC(), VerificationVersion: "v1"}
			if err := s.RecordVerifiedPaymentObservation(ctx, paid); err != nil {
				t.Fatal(err)
			}
			if err := s.ReconcileTopUpOrder(ctx, a.OrganizationID, a.OrderID); err != nil {
				t.Fatal(err)
			}
			a, _ = r.ReadTopUpAttempt(ctx, a.OrganizationID, a.OrderID)
			owner := refundAdmissionRace{ProviderTopUpOwner: wallet, loseAdmissionResponse: lost, reversal: money.OrganizationWalletReversal{ReversalID: "external-race", PaymentID: a.PaymentID, Kind: money.WalletReversalChargeback, OrganizationID: a.OrganizationID, CommercialOrderID: a.OrderID, Currency: "CNY", AmountMinor: 5000, OccurredAt: time.Now().UTC(), ProviderReference: "external-race"}}
			if err := s.EnableWalletTopUps(r, owner, p, nil, billing.TopUpAmountPolicy{}, topUpTestProtection{}, &topUpTestAuthorizer{}); err != nil {
				t.Fatal(err)
			}
			refund, err := s.ApproveTopUpRefund(ctx, "platform-admin", a.OrderID, "refund-key", "requested", 6000, a.Version)
			if err == nil {
				t.Fatal("expected admission failure")
			}
			w, err := s.ReadWallet(ctx, a.OrganizationID)
			if err != nil {
				t.Fatal(err)
			}
			if lost {
				if refund.State == "RELEASED" || w.ReservedMinor != 6000 {
					t.Fatalf("unknown admission released: %+v %+v", w, refund)
				}
			} else if refund.State != "RELEASED" || refund.Dispatched || w.AvailableMinor != 5000 || w.ReservedMinor != 0 || w.DebtMinor != 0 {
				t.Fatalf("unadmitted hold failed to converge: %+v %+v", w, refund)
			}
		})
	}
}
