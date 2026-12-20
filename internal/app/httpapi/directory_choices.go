package httpapi

import (
	"crypto/sha256"
	"slices"
	"sync"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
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
	models  map[[32]byte]qualified.DirectoryHint
	manual  bool
}

// Directory choices are short-lived evidence for new registrations. The
// four display flags beside the ID hash have no effect on membership.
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
	finish := d.beginEntries(id, kind, connection, revision, page)
	return func(status string, models []string) {
		rows := make([]qualified.DirectoryEntry, len(models))
		for i, model := range models {
			rows[i].Model = model
		}
		finish(status, rows)
	}
}

func (d *directoryChoices) beginEntries(id authidentity.AuthenticatedIdentity, kind directoryKind, connection string, revision int64, page int) func(string, []qualified.DirectoryEntry) {
	if d == nil {
		return func(string, []qualified.DirectoryEntry) {}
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
	return func(status string, models []qualified.DirectoryEntry) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.pages[scope] != pending || !pending.expires.After(d.now()) {
			return
		}
		switch {
		case status == "listed" || (kind == platformOpenAI || kind == enterpriseOpenAI || kind == platformUnified || kind == enterpriseUnified) && status == "partial":
			pending.models = make(map[[32]byte]qualified.DirectoryHint, len(models))
			for _, row := range models {
				key := sha256.Sum256([]byte(row.Model))
				// A shared image tariff identifies a selectable directory item.
				// Resolve its endpoints from the current public evidence, not a
				// ten-minute copy of the candidate flags.
				if row.ImageTokens != nil {
					pending.models[key] = qualified.DirectoryHint{}
					continue
				}
				pending.models[key] = qualified.DirectoryHint{
					Text: slices.Contains(row.Abilities, "text"), Vision: slices.Contains(row.Abilities, "vision"),
					Generation: slices.Contains(row.Abilities, "generation"), Editing: slices.Contains(row.Abilities, "editing"),
				}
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
	_, found := d.lookup(id, kind, connection, revision, model)
	return found
}

func (d *directoryChoices) hint(id authidentity.AuthenticatedIdentity, kind directoryKind, connection string, revision int64, model string) qualified.DirectoryHint {
	h, _ := d.lookup(id, kind, connection, revision, model)
	return h
}

func (d *directoryChoices) lookup(id authidentity.AuthenticatedIdentity, kind directoryKind, connection string, revision int64, model string) (qualified.DirectoryHint, bool) {
	if d == nil || model == "" || connection == "" || revision <= 0 || id.UserID == "" || id.EffectiveOrganizationID == "" || id.EffectiveMemberID == "" {
		return qualified.DirectoryHint{}, false
	}
	digest := sha256.Sum256([]byte(model))
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	var latest time.Time
	var hint qualified.DirectoryHint
	for k, p := range d.pages {
		if k.kind != kind || k.revision != revision || k.connection != connection || k.actor != id.UserID || k.member != id.EffectiveMemberID || k.org != id.EffectiveOrganizationID || !p.expires.After(now) {
			continue
		}
		if h, ok := p.models[digest]; (ok || kind == enterpriseCompatible && p.manual) && p.expires.After(latest) {
			latest, hint = p.expires, h
		}
	}
	return hint, !latest.IsZero()
}
