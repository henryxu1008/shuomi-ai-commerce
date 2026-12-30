package einomodel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBailianSystemOneChoiceUsesRegisteredTransport(t *testing.T) {
	const host = "fixture-c2.cn-beijing.maas.aliyuncs.com"
	const requestPath = "/compatible-mode/v1/systemone"
	const baseURL = "https://" + host + "/compatible-mode/v1"
	const key = "synthetic-systemone-key"
	const publicAddress = "8.8.8.8"
	const expectedWire = `{"model":"decision-model","state":"Only this question \u003c商品\u003e?","questions":{"intent":{"type":"choice","instructions":"Classify the current question.","criteria":{"CLARIFY":"CLARIFY","PRODUCT_TASK":"PRODUCT_TASK"}}}}`
	const response = `{"model":"decision-model","request_id":"fixture-tls","answers":{"intent":{"type":"choice","choice":"PRODUCT_TASK"}},"usage":{"input_tokens":125}}`

	identity := decisionChoiceIdentity()
	profile := &identity.Profile
	profile.ClientName = "fixture-systemone"
	profile.BillingMode, profile.ProviderID, profile.ModelID = aicapability.ModelPlatformPoints, "bailian", aicapability.BailianSystemOneChoiceModel
	profile.AdapterKind, profile.AdapterPolicyVersion = aicapability.BailianSystemOneChoiceAdapter, aicapability.BailianSystemOneChoiceAdapter
	profile.PromptVersion, profile.OutputSchemaVersion = aicapability.StoreRouteDecisionPromptVersion, aicapability.StoreRouteDecisionSchemaVersion
	profile.ConnectionID, profile.CredentialVersion, profile.RoutingPolicyVersion = "fixture-connection", "fixture-key-v1", "fixture-policy-v1"
	profile.EndpointIdentityDigest = EndpointIdentityDigest(baseURL)
	profile.MaximumPromptTokens, profile.MaximumInputBytes, profile.DeadlineBound = 16_384, 8192, 10*time.Second
	profile.UsageMappingVersion, profile.CostPricingVersion, profile.Currency = aicapability.BailianSystemOneChoiceUsageV1, "fixture-price", "CNY"
	profile.OfficialTariff = aicapability.OfficialModelTariff{
		UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: profile.CostPricingVersion, FXVersion: "fixture-fx",
		Model: profile.ModelID, Channel: profile.AdapterKind, Currency: profile.Currency, CNYMicrosPerCurrencyUnit: 1_000_000,
		UsageVersion: profile.UsageMappingVersion, Rates: aicapability.OfficialModelRates{InputText: 300_000},
	}
	policy := aicapability.SharedPlatformSendPolicy{Account: "fixture-payer", Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1}
	hash, err := PrepareStoreRouteChoice(identity, baseURL)
	require.NoError(t, err)

	for _, test := range []struct {
		name              string
		dnsAddress        string
		status            int
		stop, short       bool
		writerUnavailable bool
		resolves, dials   int32
		requests          int32
		err               error
	}{
		{name: "hold fails before DNS", short: true, err: ErrNotDispatched},
		{name: "original gate refuses before DNS", dnsAddress: publicAddress, status: http.StatusOK, stop: true, err: ErrNotDispatched},
		{name: "no terminal connection after claim", dnsAddress: publicAddress, status: http.StatusOK, writerUnavailable: true, err: ErrNotDispatched},
		{name: "sends once and records trusted usage", dnsAddress: publicAddress, status: http.StatusOK, resolves: 1, dials: 1, requests: 1},
		{name: "redirect does not dispatch again", dnsAddress: publicAddress, status: http.StatusTemporaryRedirect, resolves: 1, dials: 1, requests: 1, err: ErrOutcomeUnknown},
		{name: "retryable response remains unknown", dnsAddress: publicAddress, status: http.StatusServiceUnavailable, resolves: 1, dials: 1, requests: 1, err: ErrOutcomeUnknown},
		{name: "private DNS never reaches dialer", dnsAddress: "127.0.0.1", status: http.StatusOK, resolves: 1, err: ErrOutcomeUnknown},
	} {
		t.Run(test.name, func(t *testing.T) {
			var resolves, dials, requests atomic.Int32
			var authorized atomic.Bool
			server := newSystemOneTLSFixture(t, host, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				body, readErr := io.ReadAll(r.Body)
				if readErr != nil || r.Method != http.MethodPost || r.RequestURI != requestPath ||
					r.Host != host || r.TLS.ServerName != host || r.Header.Get("Authorization") != "Bearer "+key {
					t.Error("expected one authenticated System One POST to the original TLS host")
				}
				assert.Equal(t, expectedWire, string(body))
				if test.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", requestPath+"-redirect")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, response)
			}))
			roots := x509.NewCertPool()
			roots.AddCert(server.Certificate())
			transport := NewRegisteredChannelTransport()
			t.Cleanup(transport.CloseIdleConnections)
			transport.TLSClientConfig.RootCAs = roots
			var dialer net.Dialer
			transport.DialContext = publicChannelDial(func(_ context.Context, network, name string) ([]netip.Addr, error) {
				resolves.Add(1)
				if !authorized.Load() || network != "ip" || name != host {
					return nil, errors.New("unexpected resolver address or missing final send approval")
				}
				return []netip.Addr{netip.MustParseAddr(test.dnsAddress)}, nil
			}, func(ctx context.Context, network, pinned string) (net.Conn, error) {
				dials.Add(1)
				if pinned != publicAddress+":443" {
					return nil, errors.New("unexpected fixture dial target")
				}
				return dialer.DialContext(ctx, network, server.Listener.Addr().String())
			})

			ledger := &systemOneTransportLedger{stop: test.stop, writerUnavailable: test.writerUnavailable}
			if test.short {
				ledger.reserveErr = aicapability.NewError(aicapability.ErrorMemberPointLimit, "reserve", nil)
			}
			executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), BaseTransport: transport}
			answer, err := executor.GenerateStoreRouteChoice(t.Context(), identity, hash, StoreRouteChoiceAdmission{
				Resolve: func(context.Context) (QualifiedRoute, aicapability.SharedPlatformSendPolicy, error) {
					return QualifiedRoute{Profile: *profile, Endpoint: baseURL, APIKey: key, CredentialOwner: credential.PlatformOwner}, policy, nil
				},
				Authorize: func(context.Context) error { return nil },
				BeforeSend: func(context.Context) error {
					authorized.Store(true)
					return nil
				},
				OutputDigest: func(answer aicapability.DecisionChoiceAnswer) (string, error) {
					sum := sha256.Sum256([]byte(answer.Value))
					return hex.EncodeToString(sum[:]), nil
				},
			})
			require.ErrorIs(t, err, test.err)
			require.Equal(t, test.resolves, resolves.Load())
			require.Equal(t, test.dials, dials.Load())
			require.Equal(t, test.requests, requests.Load())
			require.Equal(t, identity.InvocationID, ledger.fact.InvocationID)
			require.Equal(t, hash, ledger.fact.InputHash)
			require.False(t, ledger.claimed, "the ordinary invocation claim must stay unused")
			require.Equal(t, !test.stop && !test.short, ledger.reserved)
			require.True(t, ledger.fact.ReserveBeforeSend)
			if test.short {
				require.ErrorIs(t, err, ledger.reserveErr)
				require.Len(t, ledger.records, 1)
				require.Equal(t, "reservation_failed_before_dispatch", ledger.records[0].ErrorCode)
				require.True(t, ledger.records[0].NotSent())
				return
			}
			if test.writerUnavailable {
				require.Len(t, ledger.records, 1)
				require.True(t, ledger.records[0].NotSent())
				return
			}
			if test.err != nil {
				require.Empty(t, ledger.records, "no usage or terminal fact may be invented")
				return
			}
			require.Equal(t, aicapability.DecisionChoiceAnswer{Name: "intent", Value: "PRODUCT_TASK"}, answer)
			require.Len(t, ledger.records, 1)
			record := ledger.records[0]
			require.Equal(t, ledger.fact.InvocationID, record.InvocationID)
			require.Equal(t, aicapability.InvocationSucceeded, record.Outcome)
			require.Equal(t, "fixture-tls", record.ProviderRequestID)
			require.Equal(t, &aicapability.BillableModelUsage{MappingVersion: profile.UsageMappingVersion, Complete: true, InputText: 125}, record.BillableUsage)
		})
	}
}

func (l *systemOneTransportLedger) ReserveInvocationTerminal(ctx context.Context, _, _ string) (context.Context, func(), error) {
	if l.writerUnavailable {
		return nil, nil, context.DeadlineExceeded
	}
	return ctx, func() {}, nil
}

type systemOneTransportLedger struct {
	recordingLedger
	writerUnavailable bool
	fact              aicapability.InvocationRecord
	stop              bool
}

func (l *systemOneTransportLedger) ClaimSharedPlatformDispatch(ctx context.Context, fact aicapability.InvocationRecord,
	policy aicapability.SharedPlatformSendPolicy, current func(context.Context) (aicapability.SharedPlatformSendPolicy, error),
) (bool, error) {
	l.fact = fact
	if l.stop {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	observed, err := current(ctx)
	return observed == policy && err == nil, err
}

func newSystemOneTLSFixture(t *testing.T, host string, handler http.Handler) *httptest.Server {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{host}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, public, private)
	require.NoError(t, err)
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: private}}}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}
