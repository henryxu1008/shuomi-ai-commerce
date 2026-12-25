//go:build shuomi_isolated_fx

package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	fx "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/automaticfx"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/currentapplication"
	db "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database"
	"go.temporal.io/sdk/client"
	"gorm.io/gorm"
)

// A tagged artifact is ONLY this helper. Not a serving image and never a
// replacement for an existing entrypoint. No normal image exposes this mode.
func init() { isolatedOriginalFXEntry = isolatedEntry }

var errIsolatedFX = errors.New("isolated original FX owner was not verified; do not retry")

// The private artifact's stdout remains the existing two-frame protocol.
func isolatedFXFailure(err error) error {
	return fmt.Errorf("%w; stage=%s", errIsolatedFX, fx.RetainedFXFailureStage(err))
}

type frozenOriginalFX struct {
	Installation, ConfigSHA256, HelperSHA256 string
	Address                                  string
	Task                                     fx.RetainedFXTask
	QueueEvidence                            *fx.RetainedFXQueueEvidence
}
type fxApproval struct{ Installation, Nonce string }

func isolationMatches(interfaces []net.Interface) bool {
	// Even a down bridge can subsequently come up. The host must also exclude
	// network-capable peers, Unix forwarding sockets, host mounts/capabilities.
	return len(interfaces) == 1 && interfaces[0].Flags&net.FlagLoopback != 0 && interfaces[0].Flags&net.FlagUp != 0
}
func fileSum(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", errIsolatedFX
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", errIsolatedFX
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func proofDigest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == sha256.Size && s == strings.ToLower(s)
}
func checkFrozen(f frozenOriginalFX, config string) error {
	if runtime.GOOS != "linux" || !proofDigest(f.Installation) || !proofDigest(f.ConfigSHA256) || !proofDigest(f.HelperSHA256) || f.Task.TickRun == "" || f.Task.CoordinatorRun == "" || f.Task.Namespace == "" || f.Task.TickID == "" || f.Task.OriginalDueTimerEvent < 0 {
		return errIsolatedFX
	}
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		if os.Getenv(k) != "" {
			return errIsolatedFX
		}
	}
	ni, e := net.Interfaces()
	if e != nil || !isolationMatches(ni) {
		return errIsolatedFX
	}
	// Read the running inode, not a replaceable pathname or a claimed version.
	binary, e := fileSum("/proc/self/exe")
	conf, ce := fileSum(config)
	if e != nil || ce != nil || binary != f.HelperSHA256 || conf != f.ConfigSHA256 {
		return errIsolatedFX
	}
	return nil
}
func readIsolatedFrame(ctx context.Context, r *bufio.Reader, v any) error {
	// A lost controller or missing ack is UNKNOWN, never a reason to start.
	ch := make(chan error, 1)
	go func() {
		b, e := r.ReadSlice('\n')
		if e == nil {
			d := json.NewDecoder(strings.NewReader(string(b)))
			d.DisallowUnknownFields()
			e = d.Decode(v)
			if e == nil && d.Decode(new(any)) != io.EOF {
				e = errIsolatedFX
			}
		}
		ch <- e
	}()
	select {
	case e := <-ch:
		if e == nil {
			return nil
		}
	case <-ctx.Done():
	}
	return errIsolatedFX
}

func isolatedEntry(args []string) error {
	if len(args) != 2 || args[0] != "isolated-original-fx" || !filepath.IsAbs(args[1]) {
		return errIsolatedFX
	}
	out := os.Stdout
	os.Stdout = os.Stderr // standard output is protocol-only
	in := bufio.NewReaderSize(os.Stdin, 8192)
	sig, done := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer done()
	ctx, cancel := context.WithTimeout(sig, 90*time.Second)
	defer cancel()
	var f frozenOriginalFX
	if readIsolatedFrame(ctx, in, &f) != nil || checkFrozen(f, args[1]) != nil {
		return errIsolatedFX
	}
	cfg, e := currentapplication.LoadConfig(args[1])
	if e != nil || checkFrozen(f, args[1]) != nil {
		return errIsolatedFX
	}
	deps := currentapplication.Dependencies{
		OpenProductAgent: func(ctx context.Context, c currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return db.OpenExistingReadOnlyContext(ctx, databaseConfig(c))
		},
		OpenModelRouteWriter: func(ctx context.Context, c currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return db.OpenExistingWritableContext(ctx, databaseConfig(c))
		},
		DialDataServicesWorkflow: func(ctx context.Context, address, ns string) (client.Client, func() error, error) {
			c, e := client.DialContext(ctx, client.Options{HostPort: address, Namespace: ns, Identity: f.Task.WorkerIdentity()})
			if e != nil {
				return nil, nil, e
			}
			return c, func() error { c.Close(); return nil }, nil
		}, CloseDatabase: db.Close,
	}
	approved := false
	e = currentapplication.RetainedFXOwner(ctx, cfg, f.Address, f.Task, f.QueueEvidence, deps, func(ctx context.Context) error {
		if approved || checkFrozen(f, args[1]) != nil {
			return errIsolatedFX
		}
		var token [32]byte
		if _, e := rand.Read(token[:]); e != nil {
			return errIsolatedFX
		}
		q := fxApproval{Installation: f.Installation, Nonce: hex.EncodeToString(token[:])}
		if json.NewEncoder(out).Encode(q) != nil {
			return errIsolatedFX
		}
		var a fxApproval
		if readIsolatedFrame(ctx, in, &a) != nil || a != q || checkFrozen(f, args[1]) != nil {
			return errIsolatedFX
		}
		approved = true
		return nil
	})
	if e != nil || !approved {
		return isolatedFXFailure(e)
	}
	_, e = fmt.Fprintln(out, "tick-delivered-owner-stopped")
	return e
}
