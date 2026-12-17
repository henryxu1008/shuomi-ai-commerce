//go:build podformaloffline && podbrowserpreview

package listingapp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const podBrowserAudience = "shuomi-pod-offline-browser-v1"

func podBrowserMAC(secret string, p ...string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strings.Join(p, "\n")))
	return hex.EncodeToString(m.Sum(nil))
}
func podBrowserDigest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

type podBrowserIdentity struct {
	Org    string `json:"org"`
	Actor  string `json:"actor"`
	Member string `json:"member"`
	Target string `json:"target"`
	Shop   string `json:"shop"`
}
type podBrowserEnvelope struct {
	Identity     podBrowserIdentity `json:"identity"`
	Status       string             `json:"status"`
	DraftID      string             `json:"draftId,omitempty"`
	Intent       string             `json:"intent,omitempty"`
	EffectMarker string             `json:"effectMarker,omitempty"`
	Title        string             `json:"title,omitempty"`
	Version      uint64             `json:"version,omitempty"`
}

func init() { podBrowserFixture = servePODBrowserFixture }

// Serve only from the explicit opt-in disposable fixture. No normal runtime
// registers the handler or imports its broker/session configuration.
func servePODBrowserFixture(t *testing.T, j podFormalJournal, b podFormalBinding, epoch uuid.UUID, target, title string, approved []byte, openWire func() podFormalTypedFixture) {
	t.Helper()
	endpoint, secret, identityFile := os.Getenv("POD_PREVIEW_GO_ADDR"), os.Getenv("POD_PREVIEW_BROKER_KEY"), os.Getenv("POD_PREVIEW_IDENTITY_FILE")
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || host != "127.0.0.1" || port == "0" || len(secret) != 64 || identityFile == "" {
		t.Fatal("invalid isolated broker configuration")
	}
	auth := podBrowserIdentity{b.Owner.OrganizationID, b.Owner.ActorID, b.Owner.MemberID, target, b.Merchant.Shopify.ShopKey}
	scopeBytes, err := json.Marshal(auth)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err = os.WriteFile(identityFile, scopeBytes, 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(identityFile)
	var mux sync.Mutex
	seen := map[string]int64{}
	// Serialize the test fixtures (not production synchronization); PostgreSQL
	// remains authoritative about claims, recovery, expiry and returned ACK.
	var operation sync.Mutex
	var reopened bool
	restartJournal := func() error {
		if reopened {
			return nil
		}
		pool, e := j.db.DB()
		if e != nil {
			return e
		}
		var first, newPID int
		if e = j.db.Raw("SELECT pg_backend_pid()").Row().Scan(&first); e != nil {
			return e
		}
		if e = pool.Close(); e != nil {
			return e
		}
		db, e := gorm.Open(postgres.Open(os.Getenv("POD_PREP_TEST_DSN")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if e != nil {
			return e
		}
		newPool, e := db.DB()
		if e != nil {
			return e
		}
		t.Cleanup(func() { _ = newPool.Close() })
		if e = db.Raw("SELECT pg_backend_pid()").Row().Scan(&newPID); e != nil {
			return e
		}
		if first == newPID {
			return errors.New("offline PostgreSQL connection did not restart")
		}
		j.db = db
		reopened = true
		t.Log("offline durable receipt: old PostgreSQL pool closed; new backend connection verified")
		return nil
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		peer, _, _ := net.SplitHostPort(r.RemoteAddr)
		if peer != "127.0.0.1" || r.Host != endpoint || r.URL.RawQuery != "" || r.URL.EscapedPath() != r.URL.Path ||
			!(r.URL.Path == "/receipt" && r.Method == "GET" || (r.URL.Path == "/preview" || r.URL.Path == "/confirm") && r.Method == "POST") {
			http.NotFound(w, r)
			return
		}
		raw, e := io.ReadAll(io.LimitReader(r.Body, 2049))
		if e != nil || len(raw) > 2048 || r.URL.Path != "/confirm" && len(raw) != 0 {
			http.Error(w, "bad request", 400)
			return
		}
		timestamp, nonce, signature := r.Header.Get("X-POD-Time"), r.Header.Get("X-POD-Nonce"), r.Header.Get("X-POD-Signature")
		sent, e := strconv.ParseInt(timestamp, 10, 64)
		now := time.Now().Unix()
		nonceID, nerr := uuid.Parse(nonce)
		if e != nil || nerr != nil || nonceID == uuid.Nil || nonceID.String() != nonce ||
			sent < now-15 || sent > now+3 || r.Header.Get("X-POD-Audience") != podBrowserAudience ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" ||
			!hmac.Equal([]byte(signature), []byte(podBrowserMAC(secret, podBrowserAudience, r.Method, r.URL.Path, timestamp, nonce, podBrowserDigest(raw), podBrowserDigest(scopeBytes)))) {
			http.NotFound(w, r)
			return
		}
		mux.Lock()
		for n, exp := range seen {
			if exp < now {
				delete(seen, n)
			}
		}
		_, dup := seen[nonce]
		if !dup {
			seen[nonce] = now + 20
		}
		mux.Unlock()
		if dup {
			http.NotFound(w, r)
			return
		}
		operation.Lock()
		defer operation.Unlock()
		result := podBrowserEnvelope{Identity: auth, Status: "LOCKED"}
		ctx := r.Context()
		key, e := submission.ShopifyDraftSourceKey(b.Merchant, b.ProductKey)
		if e == nil {
			state, readErr := j.read(ctx, b, epoch)
			if readErr == nil {
				result.Title, result.Version = title, b.Version
				effect, e := b.key()
				if e == nil {
					result.EffectMarker = podBrowserMAC(secret, "browser-effect", podBrowserAudience, auth.Org, auth.Actor, auth.Member, effect)
				}
				wire := openWire()
				switch {
				case state.phase == "confirmed":
					// Replicate the final read guard without ever running a transition.
					observed, err := wire.read(ctx, key, state.ack)
					fresh, renewErr := j.read(ctx, b, epoch)
					if err == nil && renewErr == nil && fresh == state && state.ack != "" && observed.GID == state.ack &&
						observed.MediaID == state.mediaID && observed.ImageSHA == b.ImageSHA && observed.ImageSize == b.ImageSize {
						result.Status, result.DraftID = "CONFIRMED", state.ack
					}
				case state.phase != "":
					result.Status = "UNKNOWN"
				case r.URL.Path == "/confirm":
					var input struct {
						Intent string `json:"intent"`
					}
					d := json.NewDecoder(strings.NewReader(string(raw)))
					d.DisallowUnknownFields()
					err := d.Decode(&input)
					var trailing any
					if err == nil && errors.Is(d.Decode(&trailing), io.EOF) && string(raw) == fmt.Sprintf("{\"intent\":%q}", input.Intent) &&
						podBrowserIntentValid(secret, b, epoch, input.Intent, time.Now().Unix()) {
						id, runErr := runPODFormal(ctx, j, b, epoch, wire, approved)
						if restartErr := restartJournal(); restartErr != nil {
							runErr = restartErr
						}
						if runErr == nil && id != "" {
							result.Status, result.DraftID = "CONFIRMED", id
						} else {
							result.Status = "UNKNOWN"
						}
					}
				default:
					if wire.p.Preflight(ctx, key) == nil {
						result.Status = "READY"
						if r.URL.Path == "/preview" {
							result.Intent = podBrowserIntent(secret, b, epoch, now+60)
						}
					}
				}
			}
		}
		data, _ := json.Marshal(result)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-POD-Response-Signature", podBrowserMAC(secret, "response", podBrowserAudience, nonce, podBrowserDigest(data)))
		_, _ = w.Write(data)
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	stop := time.NewTicker(200 * time.Millisecond)
	defer stop.Stop()
	// The launcher supplies the stop file only on the test's isolated temp root.
	stopFile := os.Getenv("POD_PREVIEW_STOP_FILE")
	if stopFile == "" {
		t.Fatal("missing dedicated stop path")
	}
	timeout := time.NewTimer(7 * time.Minute)
	defer timeout.Stop()
	for {
		select {
		case e := <-done:
			if !errors.Is(e, http.ErrServerClosed) {
				t.Fatal(e)
			}
			return
		case <-timeout.C:
			_ = server.Shutdown(context.Background())
			return
		case <-stop.C:
			if _, e := os.Stat(stopFile); e == nil {
				_ = server.Shutdown(context.Background())
				return
			}
		}
	}
}

func podBrowserIntent(secret string, b podFormalBinding, e uuid.UUID, expires int64) string {
	exp := strconv.FormatInt(expires, 10)
	return exp + "." + podBrowserMAC(secret, "intent", podBrowserAudience, collection.Digest(b), e.String(), exp)
}
func podBrowserIntentValid(secret string, b podFormalBinding, e uuid.UUID, token string, now int64) bool {
	exp, _, ok := strings.Cut(token, ".")
	deadline, err := strconv.ParseInt(exp, 10, 64)
	return ok && err == nil && deadline >= now && deadline <= now+60 && hmac.Equal([]byte(token), []byte(podBrowserIntent(secret, b, e, deadline)))
}
