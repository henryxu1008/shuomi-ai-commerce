package httpapi

import (
	"crypto/sha256"
	"sync"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
)

type directoryKind uint8

const (
	platformOpenAI directoryKind = iota
	enterpriseOpenAI
	platformBailian
	enterpriseBailian
	enterpriseCompatible
	platformUnified
	enterpriseUnified
)

type directoryScope struct {
	org, actor, member, connection string
	revision                       int64
	kind                           directoryKind
	page                           int
}

type directoryPage struct {
	expires time.Time
	models  map[[32]byte]struct{}
	manual  bool
}

// Directory choices are short-lived evidence for new registrations only.
// Never store the response, use it to authorize inference, or fetch again on save.
type directoryChoices struct {
	mu    sync.Mutex
	now   func() time.Time
	pages map[directoryScope]*directoryPage
}

func newDirectoryChoices() *directoryChoices {
	return &directoryChoices{now: time.Now, pages: make(map[directoryScope]*directoryPage)}
}

func (d *directoryChoices) beginCompatible(id authidentity.AuthenticatedIdentity, connection string, revision int64) func(string, []string) {
	return d.begin(id, enterpriseCompatible, connection, revision, 1)
}

// Invalidate on refresh, even if the request fails. A late reply cannot
// overwrite a later request. Keep other pages for multi-page selection.
func (d *directoryChoices) begin(id authidentity.AuthenticatedIdentity, kind directoryKind, connection string, revision int64, page int) func(string, []string) {
	if d == nil {
		return func(string, []string) {}
	}
	scope := directoryScope{id.EffectiveOrganizationID, id.UserID, id.EffectiveMemberID, connection, revision, kind, page}
	d.mu.Lock()
	now := d.now()
	var oldest directoryScope
	var earliest time.Time
	for k, p := range d.pages {
		if !p.expires.After(now) {
			delete(d.pages, k)
			continue
		}
		if earliest.IsZero() || p.expires.Before(earliest) {
			earliest = p.expires
			oldest = k
		}
	}
	if len(d.pages) >= 512 && d.pages[scope] == nil {
		delete(d.pages, oldest)
	}
	pending := &directoryPage{expires: now.Add(10 * time.Minute)}
	d.pages[scope] = pending
	d.mu.Unlock()
	return func(status string, models []string) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.pages[scope] != pending || !pending.expires.After(d.now()) {
			return
		}
		switch {
		case status == "listed" || (kind == platformOpenAI || kind == enterpriseOpenAI || kind == platformUnified || kind == enterpriseUnified) && status == "partial":
			pending.models = make(map[[32]byte]struct{}, len(models))
			for _, model := range models {
				pending.models[sha256.Sum256([]byte(model))] = struct{}{}
			}
		case kind == enterpriseCompatible && len(models) == 0 && (status == "empty" || status == "unsupported"):
			pending.manual = true
		}
	}
}

func (d *directoryChoices) compatible(id authidentity.AuthenticatedIdentity, connection string, revision int64, model string) bool {
	return d.contains(id, enterpriseCompatible, connection, revision, model)
}

func (d *directoryChoices) contains(id authidentity.AuthenticatedIdentity, kind directoryKind, connection string, revision int64, model string) bool {
	if d == nil || model == "" || connection == "" || revision <= 0 || id.UserID == "" || id.EffectiveOrganizationID == "" || id.EffectiveMemberID == "" {
		return false
	}
	digest := sha256.Sum256([]byte(model))
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	for k, p := range d.pages {
		if k.kind != kind || k.revision != revision || k.connection != connection || k.actor != id.UserID || k.member != id.EffectiveMemberID || k.org != id.EffectiveOrganizationID || !p.expires.After(now) {
			continue
		}
		if _, ok := p.models[digest]; ok || kind == enterpriseCompatible && p.manual {
			return true
		}
	}
	return false
}
