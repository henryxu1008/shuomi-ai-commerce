package routeconfiguration

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	_ "modernc.org/sqlite"
)

func TestFirstPriceLinkPreservesIndependentAbilities(t *testing.T) {
	ctx := t.Context()
	op := PlatformOpenAITextProbeOperator{"ops", "project", "operator", "member"}
	conn := ai.ScopedCommandID("uc-", "fixture", cred.PlatformOwner, op.Actor, "one")
	m := cred.Metadata{OrganizationID: cred.PlatformOwner, ConnectionID: conn, Provider: "openai", Region: "global", Account: "default", Channel: cred.OfficialOpenAIChannel, BaseURL: cred.OfficialOpenAIBaseURL, Revision: 1, Enabled: true, KeyPresent: true}.WithIdentity()
	target := textTestTarget{meta: m, model: "future-text", version: "before", registration: 1, source: "registered-text", registeredScope: true, enterpriseOpenAI: true}
	price := ai.ScopedCommandID("text-", "auto-price-v1", conn, op.Actor, target.model)
	before, after := d.PlatformChannel{ConnectionID: conn}, d.PlatformChannel{ConnectionID: conn}
	require.NoError(t, before.SetTextModel(d.PlatformTextModelInput{Model: target.model}, target.version))
	require.NoError(t, after.SetTextModel(d.PlatformTextModelInput{Model: target.model, PriceID: price}, "linked"))
	scope, key := d.PlatformRegisteredTextScope(conn), "auto-rate-"+uuid.NewString()
	book := &d.PlatformPricesSnapshot{Automatic: []d.AutomaticTextPrice{{ConnectionID: conn, Model: target.model, ModelVersion: "linked", PriceID: price, CredentialRevision: m.Revision}}}
	repo := &testLinkRepository{
		parent: d.Revision{ID: target.version, SchemaVersion: 1, Scope: scope, Payload: d.Payload{PlatformChannel: &before, PlatformRegisteredTextCredentialRevision: m.Revision}},
		child:  d.Revision{ID: "linked", SchemaVersion: 1, Parent: target.version, Scope: scope, Key: key, ActorID: op.Actor, Fingerprint: "same", Payload: d.Payload{PlatformChannel: &after, PlatformRegisteredTextCredentialRevision: m.Revision}},
		prices: d.Revision{Scope: d.PlatformPricesScope(), Key: key, ActorID: op.Actor, Fingerprint: "same", Payload: d.Payload{PlatformPrices: book}},
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	cfg := TextTestConfig{Operator: op, From: now.Add(-time.Hour), Until: now.Add(time.Hour), UnifiedText: true, EnterpriseRates: true, OpenAIEnterpriseText: true, Version: "policy"}
	rate := testrates.Observation{Price: testrates.Price{Provider: m.Provider, Model: target.model, Snapshot: target.model, Input: 750000, Output: 4500000, Cached: 75000}, EnterpriseMaxInput: 272000, Until: now.Add(time.Minute)}
	rate.ConfirmedSnapshot = target.model
	for _, ability := range []string{"vision", ai.CommerceActionTestAbilityV2} {
		t.Run(ability, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Dialector{DriverName: "sqlite", DSN: ":memory:"}, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			require.NoError(t, err)
			pool, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { pool.Close() })
			pool.SetMaxOpenConns(1)
			p := &TextTests{cfg: cfg, ownedCommerceProject: op.Project, ledger: store.NewGormInvocationRecorder(db)}
			s := &PlatformChannels{Catalog: &SharedCatalog{}, ProjectID: op.Project, Writer: repo, TextTests: p}
			original := s.withAbility(target, ability)
			linked := original
			linked.version = repo.child.ID
			attempt := uuid.NewString()
			q, why := p.quote(original, attempt, rate)
			require.Empty(t, why)
			e := &ai.TextTestEvidence{Ability: ability, VisionSnapshot: original.visionSnapshot(rate), Project: op.Project, RequestKey: attempt, OfferID: q.id, CredentialRevision: m.Revision, RegistrationRevision: target.registration, Expires: now.Add(30 * time.Second), InputMicros: rate.Input, OutputMicros: rate.Output, CachedMicros: rate.Cached, WorstMicros: q.worst, ReplyOK: true, InputCount: 10}
			policy := cfg.Version
			if ability == ai.CommerceActionTestAbilityV2 {
				e.PlatformCommerce = &ai.OwnedTextTestEvidence{Template: target.source, InferenceSHA: m.EndpointDigest, Snapshot: target.model, MaxInput: rate.EnterpriseMaxInput, SourceSHA: strings.Repeat("b", 64)}
				policy = ai.PlatformCommerceActionTestPolicy
			}
			probe := ai.PlatformVerificationEvidence{Reference: q.id, ClaimRevision: q.id, PriceID: q.id, Account: ai.TextTestAccount(m.Provider), ConnectionID: conn, EndpointSHA: m.EndpointDigest, TextTest: e, Sent: true, Passed: true}
			pricing, err := json.Marshal(struct {
				Version string                          `json:"version"`
				Tariff  ai.OfficialModelTariff          `json:"tariff"`
				Probe   ai.PlatformVerificationEvidence `json:"probe"`
			}{ai.TextTestVersion, ai.OfficialModelTariff{}, probe})
			require.NoError(t, err)
			usage, err := json.Marshal(ai.BillableModelUsage{MappingVersion: ai.ReferenceTextTotalsV1, Complete: true, InputText: 10, OutputText: 2})
			require.NoError(t, err)
			require.NoError(t, db.Exec(`CREATE TABLE ai_invocations (
				invocation_id,tenant_id,user_id,member_id,input_hash,started_at datetime,finished_at datetime,
				operation,capability,billing_mode,provider_id,model_id,credential_reference,prompt_version,configuration_version,policy_version,
				currency,outcome,attempt,maximum_prompt_tokens,maximum_completion_tokens,usage_known,prompt_tokens,completion_tokens,total_tokens,
				shared_dispatch_account,shared_usage_observed_at datetime,settlement_due_at datetime,official_tariff_json,billable_usage_json)`).Error)
			require.NoError(t, db.Exec("INSERT INTO ai_invocations VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,?,?,1,10,2,12,?,?,NULL,?,?)",
				ai.TextTestInvocationID(attempt), op.Organization, op.Actor, op.Member, q.wire.Digest(), now.Add(-time.Second), now,
				ai.OperationPlatformModelVerification, ai.CapabilityPlatformModelVerification, ai.ModelPlatformVerification, m.Provider, target.model, m.Reference, ai.TextTestVersion, original.version, policy,
				q.currency, ai.InvocationSucceeded, q.input, q.output, probe.Account, now, string(pricing), string(usage)).Error)
			check := func(x textTestTarget, want bool) {
				t.Helper()
				ok, err := s.testVerified(ctx, x, &rate)
				require.NoError(t, err)
				require.Equal(t, want, ok)
			}
			check(original, true)
			check(linked, true)
			if ability == "vision" {
				grant, err := s.abilityProof(ctx, original, &rate)
				require.NoError(t, err)
				proof, tested, err := s.mediaProof(ctx, linked, &rate)
				require.NoError(t, err)
				require.Equal(t, grant, proof)
				require.Equal(t, original.version, tested)
				// An exact model has no separate alias to recover.
				exact := rate
				exact.Snapshot, exact.ConfirmedSnapshot = "", ""
				evidence, err := s.mediaEvidence(ctx, linked, &exact)
				require.NoError(t, err)
				require.Equal(t, proof, evidence.proof)
				require.False(t, evidence.snapshotPending)
				checkLinkedVisionGrant(t, s, repo, original, grant)
			} else {
				prior, err := s.commerceTestQualification(ctx, original, "")
				require.NoError(t, err)
				current, err := s.commerceTestQualification(ctx, linked, "")
				require.NoError(t, err)
				require.Equal(t, prior.BoundEvidenceVersion, current.BoundEvidenceVersion)
				require.Equal(t, linked.version, current.Reference.Version)
				require.False(t, current.Ready, "a protocol receipt alone cannot supply missing capacity")
			}
			repo.prices.Fingerprint = "unpaired"
			check(linked, false)
			repo.prices.Fingerprint = "same"
			check(s.withAbility(linked, "editing"), false)
			rotated := linked
			rotated.registration++
			check(rotated, false)
			other := linked
			other.version = "later"
			check(other, false)
			other = linked
			other.meta.ConnectionID = ai.ScopedCommandID("uc-", "fixture", cred.PlatformOwner, op.Actor, "other")
			other.meta = other.meta.WithIdentity()
			check(other, false)
			require.NoError(t, db.Exec("INSERT INTO ai_invocations (invocation_id,provider_id,model_id,credential_reference,prompt_version,configuration_version,policy_version,operation,billing_mode,shared_dispatch_account,official_tariff_json,started_at,outcome) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)",
				uuid.NewString(), m.Provider, target.model, m.Reference, ai.TextTestVersion, linked.version, policy, ai.OperationPlatformModelVerification, ai.ModelPlatformVerification, probe.Account, string(pricing), now, ai.InvocationDispatched).Error)
			check(linked, false)
		})
	}
}

func checkLinkedVisionGrant(t *testing.T, s *PlatformChannels, repo *testLinkRepository, target textTestTarget, proof string) {
	t.Helper()
	const org = "enterprise"
	m := target.meta
	conn := m.ConnectionID
	account := &scopedDirectoryAccount{meta: m, reg: cred.Registration{OrganizationID: cred.PlatformOwner, ConnectionID: conn, Template: cred.OfficialMiniTemplate, Name: "fixture", Revision: target.registration}}
	accounts := categoryAccounts{scopedDirectoryStore{cred.PlatformOwner: account}}
	s.Catalog.Managed = &ManagedDefinitions{Metadata: accounts, Registrations: accounts}
	s.FixedMiniPurposes = &FixedMiniPurposes{org, conn, m.Revision, "price"}
	s.TextTests.rates = testrates.New(visionDocuments(t, target.model))
	grant := d.ModelAbilityGrant{Model: target.model, Ability: target.ability, Organization: org, Version: "published", Proof: proof}
	scope := d.ModelAbilityScope(conn)
	reader := &bailianVerificationFixture{heads: map[d.Scope]d.Revision{
		scope:             {ID: "published", Scope: scope, SchemaVersion: 1, Payload: d.Payload{ModelAbilities: &d.ModelAbilityPublication{ConnectionID: conn, Grants: []d.ModelAbilityGrant{grant}}}},
		repo.parent.Scope: repo.parent,
	}}
	s.Reader = reader
	prior, err := s.admittedMedia(t.Context(), org, target.ability, true)
	require.NoError(t, err)
	require.Len(t, prior, 1)
	reader.heads[repo.child.Scope] = repo.child
	current, err := s.admittedMedia(t.Context(), org, target.ability, false)
	require.NoError(t, err)
	require.Len(t, current, 1)
	require.Equal(t, prior[0].Version, current[0].Version)
	require.Equal(t, repo.child.ID, current[0].Target.version)
	delete(reader.heads, scope)
	current, err = s.admittedMedia(t.Context(), org, target.ability, false)
	require.NoError(t, err)
	require.Empty(t, current)
}

func visionDocuments(t *testing.T, snapshot string) http.RoundTripper {
	return unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/api/docs/pricing.md":
			body = "# Pricing\n\n    Prices per 1M tokens.\n\nStandard\n\n### Standard pricing data\n\n" +
				"| Model | Short context input | Short context output | Short context cached input | Short context 30m write | Short context 12h write | Long context input | Long context output | Long context cached input | Long context 30m write | Long context 12h write |\n" +
				"| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n| other | $2 | $10 | $0.10 | $2.5 | $5 | $4 | $15 | $0.2 | $5 | $10 |\n\n" +
				"| Model | Input | Output | Cached input |\n| --- | --- | --- | --- |\n| future-text | $0.75 | $4.50 | $0.075 |\n"
		case "/api/docs/models/future-text.md":
			line := ""
			if snapshot != "" {
				line = "- Default snapshot: `" + snapshot + "`\n"
			}
			body = "Model ID: `future-text`\n\n## Model details\n\n" + line + "- Input modalities: text, image\n- Output modalities: text\n\n" +
				"## Pricing\n\n### Text tokens\n\n| Metric | Price | Unit |\n| --- | ---: | --- |\n| Input | $0.75 | 1M tokens |\n| Cached input | $0.075 | 1M tokens |\n| Output | $4.5 | 1M tokens |\n\n" +
				"## Endpoints\n\n| Endpoint | Route | Support |\n| --- | --- | --- |\n| Responses | `v1/responses` | Supported |\n"
		default:
			t.Fatal("unexpected request", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
}
