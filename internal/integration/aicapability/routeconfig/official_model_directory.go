package routeconfiguration

import (
	"crypto/tls"
	"net/http"
	"sync"
	"time"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// OfficialModelDirectoryGrant is deployment configuration, not an API input
// or an execution qualification. For a platform channel OrganizationID is
// the actual maintainer's organization, never the reserved credential owner.
type OfficialModelDirectoryGrant struct {
	Scope          string `json:"scope"`
	OrganizationID string `json:"organizationId"`
	ConnectionID   string `json:"connectionId"`
	Revision       int64  `json:"revision"`
	Template       string `json:"template"`
}

func (g OfficialModelDirectoryGrant) Validate() error {
	if g.Revision <= 0 || g.Revision >= 1<<62 || !credential.ValidID(g.OrganizationID) || g.OrganizationID == credential.PlatformOwner ||
		!credential.IsRegisteredConnection(g.ConnectionID) || (g.Scope != "enterprise" && g.Scope != "platform") ||
		(g.Template != credential.OfficialMiniTemplate && !(g.Scope == "platform" && g.Template == credential.OpenAIResponsesTemplate)) {
		return credential.ErrInvalid
	}
	return nil
}

type officialModelDirectory struct {
	grant     OfficialModelDirectoryGrant
	secrets   credential.SecretReader
	transport http.RoundTripper
	mu        sync.Mutex
	active    bool
	next      time.Time
}

func (d *officialModelDirectory) matches(viewer, owner, connectionID string) bool {
	if d == nil || d.grant.OrganizationID != viewer || d.grant.ConnectionID != connectionID {
		return false
	}
	if d.grant.Scope == "platform" {
		return owner == credential.PlatformOwner
	}
	return viewer == owner
}

func (q *ModelQuery) SetOfficialModelDirectory(grant OfficialModelDirectoryGrant, secrets credential.SecretReader) error {
	if q == nil || q.managed == nil || q.managed.Registrations == nil || q.metadata == nil ||
		secrets == nil || grant.Validate() != nil {
		return credential.ErrInvalid
	}
	slot, other := &q.directory, q.platformDirectory
	if grant.Scope == "platform" {
		slot, other = &q.platformDirectory, q.directory
	}
	if *slot != nil || other != nil && other.grant.ConnectionID == grant.ConnectionID {
		return credential.ErrInvalid
	}
	// This transport has a fresh TLS connection, validates public addresses
	// and bypasses proxies. Use RoundTrip directly; redirects aren't followed.
	t := governed.NewRegisteredChannelTransport()
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
	t.DisableCompression = true
	t.MaxResponseHeaderBytes = 32 << 10
	*slot = &officialModelDirectory{grant: grant, secrets: secrets, transport: t}
	return nil
}

// Provider routes derive owner from the verified identity and surface. Never
// search another slot when its own grant is missing or does not match.
func (q *ModelQuery) directoryForOwner(owner string) *officialModelDirectory {
	if q == nil {
		return nil
	}
	if owner == credential.PlatformOwner {
		return q.platformDirectory
	}
	return q.directory
}

// DirectoryTarget projects only an exact existing channel, never every channel
// of the same provider. InspectProvider independently checks durable state.
func (q *ModelQuery) DirectoryTarget(viewer, owner string, c credential.ManagedConnection) bool {
	d := q.directoryForOwner(owner)
	return d.matchesDirectoryRow(viewer, owner, c) && c.Revision == d.grant.Revision
}

// DirectoryNeedsMaintenance is a platform-only hint for the already approved
// account after a key rotation. It is not directory access or a grant update.
func (q *ModelQuery) DirectoryNeedsMaintenance(viewer, owner string, c credential.ManagedConnection) bool {
	d := q.directoryForOwner(owner)
	return owner == credential.PlatformOwner && d.matchesDirectoryRow(viewer, owner, c) && c.Revision != d.grant.Revision
}

func (d *officialModelDirectory) matchesDirectoryRow(viewer, owner string, c credential.ManagedConnection) bool {
	return d.matches(viewer, owner, c.ConnectionID) && c.OrganizationID == owner &&
		c.Registration != nil && c.Registration.OrganizationID == owner && c.Registration.ConnectionID == c.ConnectionID &&
		c.Registration.Template == d.grant.Template && c.BaseURL == credential.OfficialOpenAIBaseURL &&
		c.Provider == "openai" && c.Channel == credential.OfficialOpenAIChannel && c.Region == "global" &&
		c.Revision > 0 && c.Enabled && c.KeyPresent
}

const directoryCooldown = 3 * time.Second

func (d *officialModelDirectory) begin(now time.Time) (bool, *time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active {
		at := now.Add(directoryCooldown)
		return false, &at
	}
	if now.Before(d.next) {
		at := d.next
		return false, &at
	}
	d.active = true
	return true, nil
}

func (d *officialModelDirectory) finish(result ProviderResult, sent bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active = false
	if sent {
		d.next = time.Now().UTC().Add(directoryCooldown)
		if result.RetryAfter != nil && d.next.Before(*result.RetryAfter) {
			d.next = *result.RetryAfter
		}
	}
}

func directoryRetryAfter(header string, now time.Time) *time.Time {
	retryAfter := modelQueryRetryAfter(header, now)
	limit := now.Add(time.Minute)
	if retryAfter != nil && limit.Before(*retryAfter) {
		return &limit
	}
	return retryAfter
}
