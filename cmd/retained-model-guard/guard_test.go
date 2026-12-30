package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func stamp(data any) string {
	raw, _ := json.Marshal(data)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
func publicRow(n int, parent, provider string, models map[string]d.PublicAbilities) row {
	rec := &d.PublicCapabilityRecord{Source: "public-capabilities-v1", Provider: provider, Models: models}
	scope := d.PublicCapabilityScope(provider)
	r := d.Revision{ID: fmt.Sprintf("route-11111111-1111-4111-8111-%012d", n), Scope: scope, Parent: parent, SchemaVersion: 1,
		Payload: d.Payload{PublicCapabilities: rec}, ActorID: rec.Source, PublishedAt: time.Date(2026, 12, 1, 2, 3, n, 0, time.UTC)}
	r.Key = ai.ScopedCommandID("public-", scope.Capability, scope.OrganizationID, parent, stamp(rec))
	return signedRow(r, stamp(rec))
}
func signedRow(r d.Revision, fp string) row {
	r.Digest = stamp(r.Payload)
	b, _ := json.Marshal(r)
	return row{Data: b, Fingerprint: fp, Head: true, SHA: stamp([]any{r, fp})}
}
func example() sample {
	h := "0|" + stamp("")
	return sample{Fixed: []string{h, h}, Legacy: []string{h, h, h}, Rows: []row{}}
}
func first(t *testing.T, s sample) seal {
	t.Helper()
	v, err := check(seal{Legacy: s.Legacy}, s)
	require.NoError(t, err)
	return v
}
func TestCapabilityHistoryDuringRollout(t *testing.T) {
	s := example()
	before := first(t, s)
	one := publicRow(1, d.NoRevision, "openai", map[string]d.PublicAbilities{"new-text": {Text: true}})
	second := publicRow(2, "route-11111111-1111-4111-8111-000000000001", "openai", map[string]d.PublicAbilities{"new-text": {Vision: true}, "new-editor": {Editing: true}})
	s.Rows = []row{one}
	prepared, err := check(before, s)
	require.NoError(t, err)
	one.Head = false
	s.Rows = []row{second, publicRow(3, d.NoRevision, "bailian", map[string]d.PublicAbilities{"new-image": {Generation: true}}), one}
	after, err := check(prepared, s)
	require.NoError(t, err)
	direct, err := check(before, s)
	require.NoError(t, err)
	require.Equal(t, direct, after)
	final, err := check(after, s)
	require.NoError(t, err)
	require.Equal(t, after, final)
	_, err = check(after, example())
	require.Error(t, err)
	for _, change := range []func(*sample){
		func(v *sample) { v.Rows[2].SHA = stamp("changed") },
		func(v *sample) { v.Rows[2].Head = true },
		func(v *sample) { v.Rows[0].Head = false },
		func(v *sample) { v.Rows = append(v.Rows, one) },
		func(v *sample) { v.Rows[0].Fingerprint = stamp("other") },
		func(v *sample) {
			v.Rows[0] = publicRow(4, d.NoRevision, "openai", map[string]d.PublicAbilities{"new-text": {Text: true}})
		},
		func(v *sample) {
			v.Rows[0] = publicRow(4, "route-11111111-1111-4111-8111-000000000001", "openai", map[string]d.PublicAbilities{"other": {Text: true}})
		},
		func(v *sample) {
			v.Rows[2].Data = []byte(strings.Replace(string(one.Data), "public-capabilities-v1", "wrong-owner", 1))
			v.Rows[2].SHA = stamp("new")
		},
		func(v *sample) {
			v.Rows[0].Data = []byte(strings.Replace(string(second.Data), `"payload":{`, `"payload":{"extra":true,`, 1))
		},
		func(v *sample) {
			v.Rows[0].Data = []byte(strings.Replace(string(second.Data), `"payload":{`, `"payload":{"BindingId":"hidden",`, 1))
		},
		func(v *sample) { v.Fixed[0] = "1|" + stamp("config") },
		func(v *sample) { v.Fixed[1] = "1|" + stamp("history") },
		func(v *sample) { v.Legacy[2] = "1|" + stamp("options") },
	} {
		raw, _ := json.Marshal(s)
		var bad sample
		require.NoError(t, json.Unmarshal(raw, &bad))
		change(&bad)
		_, err = check(prepared, bad)
		require.Error(t, err)
	}
}
func TestRejectUnanchoredOrMalformedSample(t *testing.T) {
	_, err := check(seal{}, example())
	require.Error(t, err)
	s := example()
	before := first(t, s)
	s.Rows = nil
	_, err = check(before, s)
	require.Error(t, err)
	s = example()
	s.Legacy[1] = "1|" + stamp("other")
	_, err = check(seal{Legacy: example().Legacy}, s)
	require.Error(t, err)
}
