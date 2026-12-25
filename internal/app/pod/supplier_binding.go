package podapp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"golang.org/x/time/rate"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/printify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/printkk"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
)

// SupplierBindingStore owns one record per enterprise/provider. Metadata
// reads explicitly omit credential fields; ChangeBinding serializes a short
// local transaction and never performs a supplier request.
type SupplierBindingStore interface {
	ReadBinding(context.Context, string, string, bool) (pod.SupplierBinding, error)
	ChangeBinding(context.Context, string, string, func(pod.SupplierBinding) (pod.SupplierBinding, bool, error)) (pod.SupplierBinding, error)
	ChangeBindingTest(context.Context, string, string, func(pod.SupplierBinding) (pod.SupplierBinding, bool, error)) (pod.SupplierBinding, error)
}
type CatalogCredentialProtection interface {
	KeyID() string
	Seal([]byte, []byte) (string, error)
	Open(string, string, []byte) ([]byte, error)
}
type SupplierBindings struct {
	service    *Service
	store      SupplierBindingStore
	protection CatalogCredentialProtection
	now        func() time.Time
	Catalog    *SupplierCatalog
	limiterMu  sync.Mutex
	limits     map[string]catalogRate
}

func NewSupplierBindings(auth collection.Authorizer, store SupplierBindingStore, protection CatalogCredentialProtection, transport http.RoundTripper, now func() time.Time) (*SupplierBindings, error) {
	if auth == nil || store == nil || protection == nil || transport == nil || now == nil {
		return nil, pod.ErrUnavailable
	}
	b := &SupplierBindings{service: &Service{Authorization: auth}, store: store, protection: protection, now: now, limits: make(map[string]catalogRate)}
	pf, e := printify.NewCatalogClient(transport, printifyBindingKeys{b}, now)
	if e != nil {
		return nil, e
	}
	pk, e := printkk.NewCatalogClient(transport, printkkBindingKeys{b}, now)
	if e != nil {
		return nil, e
	}
	b.Catalog, e = NewSupplierCatalog(b.service, b, map[string]pod.SupplierCatalogReader{pod.SupplierPrintify: pf, pod.SupplierPrintKK: pk})
	if e != nil {
		return nil, e
	}
	return b, nil
}
func (b *SupplierBindings) scope(ctx context.Context, manage bool) (collection.Scope, error) {
	if b == nil || b.service == nil {
		return collection.Scope{}, pod.ErrUnavailable
	}
	s, e := b.service.scope(ctx, supplymarket.PermissionRead)
	if e != nil {
		return collection.Scope{}, e
	}
	if manage {
		m, e := b.service.Authorization.Authorize(ctx, authz.PermissionWorkbenchSourceAccountManage)
		if e != nil || m != s {
			return collection.Scope{}, pod.ErrForbidden
		}
		if e = b.service.guard(ctx, s, supplymarket.PermissionRead); e != nil {
			return collection.Scope{}, e
		}
	}
	return s, nil
}
func (b *SupplierBindings) guard(ctx context.Context, s collection.Scope, manage bool) error {
	current, e := b.scope(ctx, manage)
	if e != nil || current != s {
		return pod.ErrForbidden
	}
	return nil
}
func (b *SupplierBindings) Metadata(ctx context.Context) ([]pod.SupplierBindingMetadata, error) {
	s, e := b.scope(ctx, false)
	if e != nil {
		return nil, e
	}
	result := make([]pod.SupplierBindingMetadata, 0, 2)
	for _, p := range []string{pod.SupplierPrintify, pod.SupplierPrintKK} {
		row, e := b.store.ReadBinding(ctx, s.OrganizationID, p, false)
		if errors.Is(e, pod.ErrNotFound) {
			result = append(result, pod.EmptySupplierBinding(p))
			continue
		}
		if e != nil || row.ValidateMetadata() != nil || row.OrganizationID != s.OrganizationID || row.Provider != p {
			return nil, pod.ErrUnavailable
		}
		result = append(result, row.Metadata(s, b.now()))
	}
	if e = b.guard(ctx, s, false); e != nil {
		return nil, e
	}
	return result, nil
}
func (b *SupplierBindings) open(row pod.SupplierBinding) (pod.SupplierCatalogSecret, error) {
	if row.ValidateSealed() != nil || !row.Configured {
		return pod.SupplierCatalogSecret{}, pod.ErrUnavailable
	}
	raw, e := b.protection.Open(row.KeyID, row.Ciphertext, row.AssociatedData())
	if e != nil {
		return pod.SupplierCatalogSecret{}, pod.ErrUnavailable
	}
	defer clear(raw)
	var secret pod.SupplierCatalogSecret
	if json.Unmarshal(raw, &secret) != nil || !secret.Valid(row.Provider) {
		return pod.SupplierCatalogSecret{}, pod.ErrUnavailable
	}
	return secret, nil
}
func sameSecret(a, c pod.SupplierCatalogSecret) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(c)
	defer clear(x)
	defer clear(y)
	return subtle.ConstantTimeCompare(x, y) == 1
}
func (b *SupplierBindings) Configure(ctx context.Context, c pod.SupplierBindingCommand) (pod.SupplierBindingMetadata, error) {
	var zero pod.SupplierBindingMetadata
	expected, secret, e := c.Validate()
	if e != nil {
		return zero, e
	}
	s, e := b.scope(ctx, true)
	if e != nil {
		return zero, e
	}
	row, e := b.store.ChangeBinding(ctx, s.OrganizationID, c.Provider, func(old pod.SupplierBinding) (pod.SupplierBinding, bool, error) {
		if e := b.guard(ctx, s, true); e != nil {
			return old, false, e
		}
		exists := old.AccountID != ""
		if exists && (old.ValidateSealed() != nil || old.OrganizationID != s.OrganizationID || old.Provider != c.Provider) {
			return old, false, pod.ErrUnavailable
		}
		if exists && old.ConfigOperationID == c.OperationID {
			if old.ConfigActor != s.ActorID || old.ConfigMember != s.MemberID || old.ConfigAction != c.Action || old.ConfigExpectedRevision != expected ||
				expected > 0 && old.AccountID != c.AccountID {
				return old, false, pod.ErrConflict
			}
			if c.Action == "save" {
				prior, e := b.open(old)
				if e != nil || !sameSecret(prior, secret) {
					return old, false, pod.ErrConflict
				}
			}
			return old, false, b.guard(ctx, s, true)
		}
		if exists && (old.Revision != expected || old.AccountID != c.AccountID) || !exists && expected != 0 || expected == math.MaxInt64 || c.Action == "disconnect" && !old.Configured {
			return old, false, pod.ErrConflict
		}
		id := old.AccountID
		if !exists {
			generated, e := uuid.NewV7()
			if e != nil {
				return old, false, pod.ErrUnavailable
			}
			id = generated.String()
		}
		next := pod.SupplierBinding{OrganizationID: s.OrganizationID, Provider: c.Provider, AccountID: id, Revision: expected + 1, Configured: c.Action == "save",
			UpdatedAt: b.now().UTC(), ConfigOperationID: c.OperationID, ConfigAction: c.Action, ConfigActor: s.ActorID, ConfigMember: s.MemberID, ConfigExpectedRevision: expected}
		if next.Configured {
			raw, e := json.Marshal(secret)
			if e != nil {
				return old, false, pod.ErrUnavailable
			}
			defer clear(raw)
			next.KeyID = b.protection.KeyID()
			next.Ciphertext, e = b.protection.Seal(raw, next.AssociatedData())
			if e != nil {
				return old, false, pod.ErrUnavailable
			}
		}
		if next.ValidateSealed() != nil {
			return old, false, pod.ErrUnavailable
		}
		if e := b.guard(ctx, s, true); e != nil {
			return old, false, e
		}
		return next, true, nil
	})
	if e != nil {
		return zero, e
	}
	if e = b.guard(ctx, s, true); e != nil {
		return zero, e
	}
	return row.Metadata(s, b.now()), nil
}

// Only Verify constructs the private, exact in-flight test capability. A
// caller cannot pass a pending-access flag through HTTP or a catalog query.
type bindingTestContext struct{}
type bindingTestGrant struct {
	Owner      collection.Scope
	Connection pod.SupplierConnection
	Key        string
}

func (b *SupplierBindings) admitted(ctx context.Context, s collection.Scope, row pod.SupplierBinding) error {
	if row.ValidateMetadata() != nil || !row.Configured || row.OrganizationID != s.OrganizationID {
		return pod.ErrForbidden
	}
	grant, testing := ctx.Value(bindingTestContext{}).(bindingTestGrant)
	if testing {
		if grant.Owner != s || grant.Connection != row.Connection() || grant.Key != row.TestOperationID || row.TestState != pod.SupplierTestChecking ||
			row.TestActor != s.ActorID || row.TestMember != s.MemberID || !b.now().Before(row.TestStartedAt.Add(30*time.Second)) {
			return pod.ErrForbidden
		}
		return b.guard(ctx, s, true)
	}
	if !row.Verified() {
		return pod.ErrForbidden
	}
	return b.guard(ctx, s, false)
}
func (b *SupplierBindings) ResolveCatalogConnection(ctx context.Context, s collection.Scope, provider, id string) (pod.SupplierConnection, error) {
	if !pod.ValidCatalogProvider(provider) || b.guard(ctx, s, false) != nil {
		return pod.SupplierConnection{}, pod.ErrForbidden
	}
	row, e := b.store.ReadBinding(ctx, s.OrganizationID, provider, false)
	if e != nil || row.Provider != provider || row.AccountID != id || b.admitted(ctx, s, row) != nil {
		return pod.SupplierConnection{}, pod.ErrForbidden
	}
	return row.Connection(), nil
}
func (b *SupplierBindings) catalogSecret(ctx context.Context, s collection.Scope, c pod.SupplierConnection) (pod.SupplierCatalogSecret, error) {
	// Metadata/capability checks occur before even reading the sealed record.
	current, e := b.ResolveCatalogConnection(ctx, s, c.Provider, c.AccountID)
	if e != nil || current != c {
		return pod.SupplierCatalogSecret{}, pod.ErrForbidden
	}
	if !b.allowRead(c) {
		return pod.SupplierCatalogSecret{}, pod.ErrUnavailable
	}
	row, e := b.store.ReadBinding(ctx, s.OrganizationID, c.Provider, true)
	if e != nil || row.Connection() != c || b.admitted(ctx, s, row) != nil {
		return pod.SupplierCatalogSecret{}, pod.ErrForbidden
	}
	secret, e := b.open(row)
	if e != nil {
		return pod.SupplierCatalogSecret{}, e
	}
	current, e = b.ResolveCatalogConnection(ctx, s, c.Provider, c.AccountID)
	if e != nil || current != c {
		return pod.SupplierCatalogSecret{}, pod.ErrForbidden
	}
	return secret, nil
}

type printifyBindingKeys struct{ b *SupplierBindings }

func (k printifyBindingKeys) ReadCatalogCredential(ctx context.Context, s collection.Scope, c pod.SupplierConnection) (printify.CatalogCredentials, error) {
	if c.Provider != pod.SupplierPrintify {
		return printify.CatalogCredentials{}, pod.ErrForbidden
	}
	v, e := k.b.catalogSecret(ctx, s, c)
	if e != nil {
		return printify.CatalogCredentials{}, e
	}
	return printify.CatalogCredentials{Scope: s, Connection: c, Token: v.Token}, nil
}

type printkkBindingKeys struct{ b *SupplierBindings }

func (k printkkBindingKeys) ReadCatalogCredential(ctx context.Context, s collection.Scope, c pod.SupplierConnection) (printkk.CatalogCredentials, error) {
	if c.Provider != pod.SupplierPrintKK {
		return printkk.CatalogCredentials{}, pod.ErrForbidden
	}
	v, e := k.b.catalogSecret(ctx, s, c)
	if e != nil {
		return printkk.CatalogCredentials{}, e
	}
	return printkk.CatalogCredentials{Scope: s, Connection: c, APIKey: v.APIKey, Secret: v.Secret}, nil
}

type SupplierVerifyResult struct {
	Binding pod.SupplierBindingMetadata
	Page    *pod.CatalogPage
}

// Verify makes a single explicit list request. The durable claim precedes any
// credential reads; repeating an acknowledged or uncertain command never sends
// it again. Test generation fences replay of earlier keys at the same revision.
func (b *SupplierBindings) Verify(ctx context.Context, selected CatalogAccountSelection, key, expectedGeneration string) (SupplierVerifyResult, error) {
	var zero SupplierVerifyResult
	gen, e := pod.ParseSupplierRevision(expectedGeneration)
	if e != nil || !collection.ValidID(key) || !pod.ValidCatalogProvider(selected.Provider) || !collection.ValidID(selected.AccountID) {
		return zero, pod.ErrInvalid
	}
	if rev, e := pod.ParseSupplierRevision(selected.Revision); e != nil || rev < 1 {
		return zero, pod.ErrInvalid
	}
	s, e := b.scope(ctx, true)
	if e != nil {
		return zero, e
	}
	c := pod.SupplierConnection{OrganizationID: s.OrganizationID, Provider: selected.Provider, AccountID: selected.AccountID, Revision: selected.Revision}
	attempt := false
	row, e := b.store.ChangeBindingTest(ctx, s.OrganizationID, selected.Provider, func(old pod.SupplierBinding) (pod.SupplierBinding, bool, error) {
		if b.guard(ctx, s, true) != nil {
			return old, false, pod.ErrForbidden
		}
		if old.AccountID == "" || old.ValidateMetadata() != nil || !old.Configured || old.Connection() != c {
			return old, false, pod.ErrConflict
		}
		if old.TestOperationID == key {
			if old.TestActor != s.ActorID || old.TestMember != s.MemberID || old.TestGeneration != gen+1 {
				return old, false, pod.ErrConflict
			}
			return old, false, nil
		}
		now := b.now().UTC()
		if old.TestGeneration != gen || gen == math.MaxInt64 || old.TestState == pod.SupplierTestChecking && now.Before(old.TestStartedAt.Add(30*time.Second)) {
			return old, false, pod.ErrConflict
		}
		old.VerifiedRevision = 0
		old.VerifiedAt = time.Time{}
		old.EvidenceSHA256 = ""
		old.TestState = pod.SupplierTestChecking
		old.TestRevision = old.Revision
		old.TestGeneration = gen + 1
		old.TestOperationID = key
		old.TestActor = s.ActorID
		old.TestMember = s.MemberID
		old.TestStartedAt = now
		if old.ValidateMetadata() != nil {
			return old, false, pod.ErrUnavailable
		}
		attempt = true
		return old, true, b.guard(ctx, s, true)
	})
	if e != nil {
		return zero, e
	}
	if b.guard(ctx, s, true) != nil {
		return zero, pod.ErrForbidden
	}
	if !attempt {
		return SupplierVerifyResult{Binding: row.Metadata(s, b.now())}, nil
	}
	testCtx := context.WithValue(ctx, bindingTestContext{}, bindingTestGrant{s, c, key})
	page, readErr := b.Catalog.List(testCtx, selected, pod.CatalogQuery{Page: 1, Size: 1})
	// No detached retry or readback calls. If the request or member has gone
	// away, the claim remains uncertain and metadata readback is sufficient.
	if errors.Is(readErr, pod.ErrUnknown) || ctx.Err() != nil || b.guard(ctx, s, true) != nil {
		return zero, pod.ErrUnknown
	}
	row, e = b.store.ChangeBindingTest(ctx, s.OrganizationID, selected.Provider, func(old pod.SupplierBinding) (pod.SupplierBinding, bool, error) {
		if b.guard(ctx, s, true) != nil || old.ValidateMetadata() != nil || old.Connection() != c || old.TestState != pod.SupplierTestChecking || old.TestOperationID != key ||
			old.TestGeneration != gen+1 || old.TestActor != s.ActorID || old.TestMember != s.MemberID {
			return old, false, pod.ErrConflict
		}
		if readErr == nil {
			old.VerifiedRevision = old.Revision
			old.VerifiedAt = page.Evidence.ObservedAt
			old.EvidenceSHA256 = page.Evidence.SHA256
			old.TestState = pod.SupplierTestVerified
		} else {
			old.TestState = pod.SupplierTestFailed
		}
		if old.ValidateMetadata() != nil {
			return old, false, pod.ErrUnavailable
		}
		return old, true, b.guard(ctx, s, true)
	})
	if e != nil {
		return zero, pod.ErrUnknown
	}
	if b.guard(ctx, s, true) != nil {
		return zero, pod.ErrUnknown
	}
	result := SupplierVerifyResult{Binding: row.Metadata(s, b.now())}
	if readErr == nil {
		result.Page = &page
	}
	return result, nil
}

// One bounded non-waiting bucket per local supplier account, independent of
// credential rotation. A short deliberate product/factory browsing sequence
// fits the burst; no queued retries or cross-tenant sharing of authorization.
type catalogRate struct {
	limiter *rate.Limiter
	last    time.Time
}

func (b *SupplierBindings) allowRead(c pod.SupplierConnection) bool {
	b.limiterMu.Lock()
	defer b.limiterMu.Unlock()
	now := b.now()
	key := c.OrganizationID + "\x00" + c.Provider + "\x00" + c.AccountID
	slot, ok := b.limits[key]
	if !ok {
		if len(b.limits) >= 4096 {
			for k, v := range b.limits {
				if now.Sub(v.last) > 2*time.Minute {
					delete(b.limits, k)
				}
			}
			if len(b.limits) >= 4096 {
				return false
			}
		}
		slot = catalogRate{limiter: rate.NewLimiter(rate.Every(2*time.Second), 10)}
	}
	slot.last = now
	b.limits[key] = slot
	return slot.limiter.AllowN(now, 1)
}
