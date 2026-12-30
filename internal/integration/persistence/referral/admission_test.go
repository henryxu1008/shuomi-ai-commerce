//go:build integration

package referral

import (
	"context"
	"errors"
	domain "github.com/henryxu1008/shuomi-ai-commerce/internal/referral"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPostgresIPLimitAcrossRepositoryInstances(t *testing.T) {
	_, db := ownedDatabase(t)
	a, err := New(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	// The 100 ms cleanup deadline is for admission, not cold TCP handshakes.
	// Warm all eight available connections before releasing the 20 contenders.
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxIdleConns(pool.Stats().MaxOpenConnections)
	func() {
		for i := 0; i < pool.Stats().MaxOpenConnections; i++ {
			conn, err := pool.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
		}
	}()
	now := time.Now().UTC()
	var allowed, limited atomic.Int32
	var wg sync.WaitGroup
	for n := 0; n < 20; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			r := a
			if n%2 == 0 {
				r = b
			}
			err := r.AllowIP(context.Background(), "controlled-ip-hash", now)
			if err == nil {
				allowed.Add(1)
			} else if errors.Is(err, domain.ErrLimited) {
				limited.Add(1)
			} else {
				t.Errorf("unexpected limit result %v", err)
			}
		}(n)
	}
	wg.Wait()
	if allowed.Load() != 5 || limited.Load() != 15 {
		t.Fatalf("allowed=%d limited=%d", allowed.Load(), limited.Load())
	}
	if err = a.AllowIP(context.Background(), "controlled-ip-hash", now.Add(time.Minute)); err != nil {
		t.Fatalf("next window=%v", err)
	}
}
