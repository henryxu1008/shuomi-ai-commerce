// Command retained-model-guard compares two authenticated operator observations.
// It has no database, provider, publication or Docker client. The fixed query is
// executed by the retained adapter in the same read-only owner transaction.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

//go:embed snapshot.sql
var query string

type row struct {
	Data        json.RawMessage
	Fingerprint string
	SHA         string
	Head        bool
}
type sample struct {
	Fixed  []string
	Legacy []string
	Rows   []row
}

// No documents, identities, keys, rates or credential references in the receipt.
// Each chain is ordered oldest first. Every append must extend the last observation.
type seal struct {
	Fixed  []string
	Legacy []string
	Chains map[string][]string
}
type request struct {
	Before  seal
	Current sample
}
type node struct {
	d.Revision
	sha  string
	head bool
	raw  json.RawMessage
}

var (
	invalid   = errors.New("invalid or incomplete model history")
	protected = errors.New("protected model selection, option or history changed")
	review    = errors.New("price, eligibility or unrecognized maintenance change requires review")
)

func hash(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size && s == strings.ToLower(s)
}
func validFacts(v []string, n int) bool {
	if len(v) != n {
		return false
	}
	for _, f := range v {
		raw, sum, _ := strings.Cut(f, "|")
		count, e := strconv.ParseUint(raw, 10, 64)
		if e != nil || strconv.FormatUint(count, 10) != raw || !hash(sum) {
			return false
		}
	}
	return true
}
func decode(data []byte, v any) error {
	in := json.NewDecoder(bytes.NewReader(data))
	in.DisallowUnknownFields()
	if in.Decode(v) != nil || in.Decode(new(any)) != io.EOF {
		return invalid
	}
	return nil
}
func digest(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func parse(x row) (node, error) {
	var r d.Revision
	if decode(x.Data, &r) != nil || !hash(x.SHA) || !hash(x.Fingerprint) || !hash(r.Digest) || r.PublishedAt.IsZero() ||
		r.SchemaVersion != 1 || !r.Scope.Valid() || r.Parent == "" || !d.ValidFact(r.Key, 128) || !d.ValidFact(r.ActorID, 128) {
		return node{}, invalid
	}
	id, err := uuid.Parse(strings.TrimPrefix(r.ID, "route-"))
	if err != nil || id.Version() != 4 || r.ID != "route-"+id.String() {
		return node{}, invalid
	}
	r.PublishedAt = r.PublishedAt.UTC()
	// PostgreSQL stores the publication timestamp in microseconds. The
	// publisher's JSONB observations retain nanoseconds. Recover only the
	// proven lower bound within that exact same database microsecond.
	if p := r.Payload.PlatformPrices; p != nil {
		observe := func(t time.Time) {
			if t.After(r.PublishedAt) && t.Truncate(time.Microsecond).Equal(r.PublishedAt.Truncate(time.Microsecond)) {
				r.PublishedAt = t.UTC()
			}
		}
		for _, v := range p.Prices {
			observe(v.VerifiedAt)
		}
		for _, v := range p.FX {
			observe(v.VerifiedAt)
		}
		for _, v := range p.Automatic {
			if v.Draft != nil {
				observe(v.Draft.VerifiedAt)
			}
		}
	}
	r.Fingerprint = x.Fingerprint
	return node{r, x.SHA, x.Head, x.Data}, nil
}

// JSONB keys are case-sensitive. Go struct decoding also accepts aliases.
// Compare the persisted payload with the publisher's exact field set, ignoring
// only object order and whitespace, without rounding large prices to floats.
func canonicalPayload(n node) bool {
	var data struct {
		Payload json.RawMessage `json:"payload"`
	}
	raw, err := json.Marshal(n.Payload)
	if err != nil || json.Unmarshal(n.raw, &data) != nil {
		return false
	}
	decodeValue := func(b []byte) any {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		var value any
		if d.Decode(&value) != nil {
			return nil
		}
		return value
	}
	return reflect.DeepEqual(decodeValue(data.Payload), decodeValue(raw))
}

type reader struct{ d.Revision }

func (r reader) Current(context.Context, d.Scope) (d.Revision, error) { return r.Revision, nil }

func validPublic(prev *d.Revision, r d.Revision) bool {
	p := r.Payload.PublicCapabilities
	if p == nil || r.Payload != (d.Payload{PublicCapabilities: p}) || p.Source != "public-capabilities-v1" || r.ActorID != p.Source ||
		r.Scope != d.PublicCapabilityScope(p.Provider) || r.Fingerprint != digest(p) ||
		r.Key != ai.ScopedCommandID("public-", r.Scope.Capability, r.Scope.OrganizationID, r.Parent, r.Fingerprint) {
		return false
	}
	if _, e := d.ReadPublicCapabilities(context.Background(), reader{r}, p.Provider); e != nil {
		return false
	}
	if prev == nil {
		return r.Parent == d.NoRevision
	}
	old := prev.Payload.PublicCapabilities
	if old == nil || maps.Equal(old.Models, p.Models) {
		return false
	}
	for model := range old.Models {
		if _, ok := p.Models[model]; !ok {
			return false
		}
	}
	return true
}

func ordered(rows map[string]node) ([]node, error) {
	var head string
	for id, r := range rows {
		if r.head {
			if head != "" {
				return nil, invalid
			}
			head = id
		}
	}
	var chain []node
	for head != d.NoRevision {
		n, ok := rows[head]
		if !ok || len(chain) >= len(rows) {
			return nil, invalid
		}
		chain = append(chain, n)
		head = n.Parent
	}
	if len(chain) != len(rows) {
		return nil, invalid
	}
	slices.Reverse(chain)
	return chain, nil
}

// The original guarded head is trusted by row digest, including any manual
// history. Check each subsequent link independently, not just the final tariff.
func advance(chain []node, old []string, initial bool) ([]string, error) {
	if len(chain) < len(old) {
		return nil, protected
	}
	path := make([]string, 0, len(chain))
	ids := make([]string, 0, len(chain))
	var prev *d.Revision
	for i, n := range chain {
		r := n.Revision
		if i < len(old) && n.sha != old[i] {
			return nil, protected
		}
		if prev != nil && r.Scope != prev.Scope {
			return nil, invalid
		}
		if i >= len(old) && !(initial && r.Scope == d.PlatformPricesScope()) {
			if r.Digest != digest(r.Payload) || !canonicalPayload(n) || r.RollbackFrom != "" {
				return nil, review
			}
			if r.Scope == d.PlatformPricesScope() {
				if prev == nil || !validBook(*prev) || !validBook(r) || (!validFX(*prev, r) && !validRenewal(*prev, r, ids)) {
					return nil, review
				}
			} else if !validPublic(prev, r) {
				return nil, review
			}
		}
		path = append(path, n.sha)
		ids = append(ids, r.ID)
		prev = &chain[i].Revision
	}
	return path, nil
}
func validBook(r d.Revision) bool {
	p := r.Payload.PlatformPrices
	return p != nil && r.Payload == (d.Payload{PlatformPrices: p}) && r.Digest == digest(r.Payload) && p.Validate(r.PublishedAt) == nil
}

func check(before seal, s sample) (seal, error) {
	if !validFacts(before.Legacy, 3) || !validFacts(s.Legacy, 3) || !validFacts(s.Fixed, 2) || s.Rows == nil {
		return seal{}, invalid
	}
	initial := before.Chains == nil && before.Fixed == nil
	if initial {
		// Bootstrap only against the signed exact legacy route/option digests.
		if !slices.Equal(s.Legacy, before.Legacy) {
			return seal{}, protected
		}
	} else if before.Chains == nil || !slices.Equal(s.Fixed, before.Fixed) || s.Legacy[2] != before.Legacy[2] {
		return seal{}, protected
	}
	groups := map[string]map[string]node{}
	for _, x := range s.Rows {
		n, e := parse(x)
		if e != nil {
			return seal{}, e
		}
		cap := n.Scope.Capability
		if groups[cap] == nil {
			groups[cap] = map[string]node{}
		}
		if _, duplicate := groups[cap][n.ID]; duplicate {
			return seal{}, invalid
		}
		groups[cap][n.ID] = n
	}
	for cap, rows := range before.Chains {
		if len(rows) == 0 || groups[cap] == nil {
			return seal{}, protected
		}
	}
	after := seal{s.Fixed, s.Legacy, map[string][]string{}}
	for cap, g := range groups {
		chain, e := ordered(g)
		if e != nil {
			return seal{}, e
		}
		path, e := advance(chain, before.Chains[cap], initial)
		if e != nil {
			return seal{}, e
		}
		after.Chains[cap] = path
	}
	if !initial && reflect.DeepEqual(before.Chains[d.PlatformPricesCapability], after.Chains[d.PlatformPricesCapability]) &&
		!slices.Equal(before.Legacy, s.Legacy) {
		return seal{}, protected
	}
	return after, nil
}
func run(args []string, in io.Reader, out io.Writer) error {
	if slices.Equal(args, []string{"--query"}) {
		_, err := io.WriteString(out, query)
		return err
	}
	if !slices.Equal(args, []string{"--verify"}) {
		return invalid
	}
	const limit = 64 << 20
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	var req request
	if err != nil || len(data) > limit || decode(data, &req) != nil {
		return invalid
	}
	result, err := check(req.Before, req.Current)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
}
