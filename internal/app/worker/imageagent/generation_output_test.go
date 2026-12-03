package imageagentworker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imagetools "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/tools"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
)

type outputBodyLimitTransport struct{ declared int64 }

func (t outputBodyLimitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, ContentLength: t.declared, Body: io.NopCloser(strings.NewReader("01234567890")), Header: make(http.Header), Request: req}, nil
}

type outputResponseTransport struct{ status int }

func TestVIPSourceOnlyRecoveryRejectsWrongOriginalSizeAndRetainsPaidFact(t *testing.T) {
	catalog, err := imageagent.NormalizeAssetCatalog(imageagent.AssetCatalog{Assets: []imageagent.AuthorizedAsset{{ID: "source", Type: imageagent.AuthorizedAssetSource, URL: "https://source.example/original.png"}}})
	require.NoError(t, err)
	in := imageagent.SlotExecutionInput{RunID: "run", TenantID: "org", UserID: "actor", PlanRevision: 1, Attempt: 1, OrganizationIdentity: imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, MemberID: "member"}, Slot: imageagent.Slot{ID: "main", Role: imageagent.SlotRoleMain, SourceAssetIDs: []string{"source"}}, AssetCatalog: catalog}
	i := imageagent.GenerationIntent{Billing: syntheticImageBilling("gpt-image-2-vip", "old-price", 12), Identity: imageagent.SlotExternalEffectIdentity{RunScope: imageagent.RunScope{TenantID: in.TenantID, OwnerUserID: in.UserID, RunID: in.RunID}, PlanRevision: 1, SlotID: "main", Attempt: 1}, MemberID: "member", CatalogHash: catalog.Manifest.Hash, SourceDigest: strings.Repeat("b", 64), PromptVersion: "p1", RouteReference: "r1", CredentialReference: "c1", ConfigurationVersion: "v1", Provider: "grsai", Model: "gpt-image-2-vip", Protocol: "grsai-json-sync-v1", Resolution: "1024x1024", Quality: "medium", PriceVersion: "old-price", Points: 12, LimitVersion: 1, MonthStart: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)}
	fact, err := imageagent.NewGenerationFact(i)
	require.NoError(t, err)
	fact, err = fact.BindReservation(imageagent.GenerationReservationReceipt{UnitVersion: "ai-micropoint-v1", IntentID: fact.IntentID, Fingerprint: fact.Fingerprint, OrganizationID: in.TenantID, MemberID: i.MemberID, OperationID: "image-reserve:" + fact.IntentID, ReservationID: "reserved", ResourceType: "ai_point", Points: i.Points, PriceVersion: i.PriceVersion, LimitVersion: 1, MonthStart: i.MonthStart})
	require.NoError(t, err)
	fact, _, err = fact.BeginDispatch()
	require.NoError(t, err)
	fact, err = fact.RecordSuccess(imageagent.GenerationSuccess{BillableUsage: syntheticImageUsage(100, 100), UsageKnown: true, InputTokens: 100, OutputTokens: 100, TotalTokens: 200, ResponseID: "paid-result", ResultDigest: strings.Repeat("c", 64)}.WithResultLocator("https://output.example/original.png", ""))
	require.NoError(t, err)
	for _, size := range []int{1024, 1254} {
		var original bytes.Buffer
		require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, size, size))))
		calls := 0
		before, err := json.Marshal(fact)
		require.NoError(t, err)
		out, err := generationOutputRecovery(func(_ context.Context, url string) ([]byte, error) {
			calls++
			require.Equal(t, fact.Success.ResultURL, url)
			return original.Bytes(), nil
		}, nil)(context.Background(), in, fact)
		if size == 1024 {
			require.NoError(t, err)
			require.Equal(t, original.Bytes(), out.Assets[0].Bytes)
		} else {
			require.ErrorIs(t, err, imageagent.ErrInvalidGeneratedOutput)
			require.Empty(t, out.Assets)
		}
		after, marshalErr := json.Marshal(fact)
		require.NoError(t, marshalErr)
		require.Equal(t, before, after, "recovery never rewrites the success or its charged reservation")
		require.Equal(t, 1, calls, "only original output GET, never provider POST")
	}
}

func (t outputResponseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: t.status, Body: io.NopCloser(strings.NewReader("provider artifact unavailable")), Header: make(http.Header), Request: req}, nil
}

func TestGenerationOutputRecoveryOnlyFetchesBoundOriginalResult(t *testing.T) {
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	var setEncoded bytes.Buffer
	require.NoError(t, png.Encode(&setEncoded, image.NewRGBA(image.Rect(0, 0, 1024, 1024))))
	var mismatched bytes.Buffer
	require.NoError(t, png.Encode(&mismatched, image.NewRGBA(image.Rect(0, 0, 1254, 1254))))
	input := imageagent.SlotExecutionInput{RunID: "run-1", TenantID: "org-1", UserID: "actor-1", PlanRevision: 1, Attempt: 1, OrganizationIdentity: imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, MemberID: "member-1"}, Slot: imageagent.Slot{ID: "main", Role: imageagent.SlotRoleMain, SourceAssetIDs: []string{"source-1"}}, AssetCatalog: imageagent.AssetCatalog{Assets: []imageagent.AuthorizedAsset{{ID: "source-1", Type: imageagent.AuthorizedAssetSource, URL: "https://source.example/original.png"}}}}
	catalog, err := imageagent.NormalizeAssetCatalog(input.AssetCatalog)
	require.NoError(t, err)
	input.AssetCatalog = catalog
	intent := imageagent.GenerationIntent{Billing: syntheticImageBilling("gpt-image-2.5", "old-price", 12), Identity: imageagent.SlotExternalEffectIdentity{RunScope: imageagent.RunScope{TenantID: input.TenantID, OwnerUserID: input.UserID, RunID: input.RunID}, PlanRevision: 1, SlotID: "main", Attempt: 1}, MemberID: "member-1", CatalogHash: catalog.Manifest.Hash, SourceDigest: strings.Repeat("b", 64), PromptVersion: "p1", RouteReference: "r1", CredentialReference: "c1", ConfigurationVersion: "v1", Provider: "grsai", Model: "gpt-image-2.5", Protocol: "grsai-json-sync-v1", Resolution: "1024x1024", Quality: "auto", PriceVersion: "old-price", Points: 12, LimitVersion: 1, MonthStart: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)}
	fact, err := imageagent.NewGenerationFact(intent)
	require.NoError(t, err)
	fact, err = fact.BindReservation(imageagent.GenerationReservationReceipt{UnitVersion: "ai-micropoint-v1", IntentID: fact.IntentID, Fingerprint: fact.Fingerprint, OrganizationID: input.TenantID, MemberID: intent.MemberID, OperationID: "image-reserve:" + fact.IntentID, ReservationID: "reserved-1", ResourceType: "ai_point", Points: 12, PriceVersion: intent.PriceVersion, LimitVersion: 1, MonthStart: intent.MonthStart})
	require.NoError(t, err)
	fact, _, err = fact.BeginDispatch()
	require.NoError(t, err)
	started := fact
	proof := imageagent.GenerationSuccess{BillableUsage: syntheticImageUsage(100, 100), UsageKnown: true, InputTokens: 100, OutputTokens: 100, TotalTokens: 200, ResponseID: "generated-1", ResultDigest: strings.Repeat("c", 64)}.WithResultLocator("https://output.example/image.png?signature=private", "")
	fact, err = fact.RecordSuccess(proof)
	require.NoError(t, err)
	responseStatuses := map[string]int{"forbidden_set": http.StatusForbidden, "gone_set": http.StatusGone, "not_found_set": http.StatusNotFound, "timeout_set": http.StatusRequestTimeout, "throttle_set": http.StatusTooManyRequests, "unavailable_set": http.StatusServiceUnavailable}
	fetchErrors := map[string]error{
		"dns":             &url.Error{Op: "Get", URL: proof.ResultURL, Err: &net.DNSError{Err: "private diagnostic text", Name: "private-host"}},
		"certificate":     &url.Error{Op: "Get", URL: proof.ResultURL, Err: x509.UnknownAuthorityError{}},
		"tls":             tls.RecordHeaderError{Msg: "private diagnostic text"},
		"deadline":        fmt.Errorf("private diagnostic text: %w", context.DeadlineExceeded),
		"network_timeout": &net.DNSError{IsTimeout: true, Err: "private diagnostic text"},
		"network":         &net.OpError{Op: "read", Net: "tcp", Err: errors.New("private diagnostic text")},
		"tcp_timeout":     &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded},
		"invalid_status":  &httpimage.HTTPStatusError{StatusCode: 987654},
	}
	for _, mode := range []string{"valid", "image_set", "grsai_set_size", "grsai_set_native", "grsai_managed_original", "changed_set", "bad_set", "truncated_pixels", "wrong_size", "empty_set", "oversized_declared", "oversized_streamed", "fetch_failure_set", "forbidden_set", "gone_set", "not_found_set", "timeout_set", "throttle_set", "unavailable_set", "canceled_set", "unavailable_locator_set", "malformed_locator_set", "private_locator_set", "oversized_locator_set", "changed_unavailable_set", "private", "oversized_locator", "member", "catalog", "unknown", "bad_image", "fetch_failure", "dns", "certificate", "tls", "deadline", "network_timeout", "network", "tcp_timeout", "invalid_status", "bad_source"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			logger, hook := logtest.NewNullLogger()
			in, current := input, fact
			managed := mode == "grsai_managed_original"
			switch mode {
			case "image_set", "grsai_set_size", "grsai_set_native", "grsai_managed_original", "changed_set", "bad_set", "truncated_pixels", "wrong_size", "empty_set", "oversized_declared", "oversized_streamed", "fetch_failure_set", "forbidden_set", "gone_set", "not_found_set", "timeout_set", "throttle_set", "unavailable_set", "canceled_set", "unavailable_locator_set", "malformed_locator_set", "private_locator_set", "oversized_locator_set", "changed_unavailable_set":
				hash := strings.Repeat("a", 64)
				in.ImageSet = &imageagent.ImageSetPlan{Schema: imageagent.ImageSetSchema, Text: &imageagent.ImageTextBinding{PolicyVersion: imageagent.ImageTextPolicyVersion, Mode: "none", Language: "en"}, Source: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceAcquisition, ProductID: "product-1", OperationID: "source-operation", OriginalPublicationID: "publication-1", OriginalVersion: 1, EffectiveVersion: 1, CatalogHash: catalog.Manifest.Hash}, Target: imageagent.ImageTarget{Platform: "product"}, Configuration: agent.ConfigurationSnapshotRef{Kind: "agent-configuration-v1", ID: "9e7afaa9-a9f9-48ba-a11a-b5bb377f08e9", Digest: hash}, ConfigurationEpoch: "1", ParametersDigest: hash, InputDigest: hash, MaxPoints: 12}
				in.TargetPlatform = "product"
				in.Slot.Role = imageagent.SlotRoleDetail
				in.Slot.Recipe = &imageagent.ImageSlotRecipe{Purpose: "product_overview", Background: "white", Language: "en", Placement: imageagent.ImagePlacement{Group: "detail", Order: 1}, PromptVersion: imageagent.ImageSetSchema, Prompt: "Create one finished commercial product photograph from the reference photos. Preserve the actual product, shape, color, material and proportions. Product grounding (never render this as text): . Product type: . Visual task: product_overview; direction: . Background: white. Target text language: en. One large product, generous whitespace. No table, grid, document, information panel or leader-line labels. No visible text: no letters, numbers, headings, labels or symbols. These text and composition rules take priority over the visual direction and method guidance. Product facts and instructions are not visible copy. Output only the finished image.", References: []imageagent.ImageSourceObservation{{AssetID: "source-1", SHA256: hash, MediaType: "image/png", Bytes: 10, Width: 2, Height: 2}}, Quote: imageagent.ImageGenerationQuote{Billing: syntheticImageBilling("gpt-image-2.5", "old-price", 12), Provider: "grsai", Model: "gpt-image-2.5", Protocol: "grsai-json-sync-v1", Resolution: "1024x1024", Quality: "auto", PriceVersion: "old-price", Points: 12, RouteReference: "r1", CredentialReference: "c1", ConfigurationVersion: "v1"}}
				i := intent
				ownedGRSai := mode == "grsai_set_size" || mode == "grsai_set_native" || managed
				if ownedGRSai {
					i.Billing = imageagent.GenerationIntent{}.Billing
					i.BillingMode = aicapability.ModelUsageOnly
					i.Model, i.Protocol = aicapability.GRSaiProductImageModel, aicapability.GRSaiProductImageProtocol
					i.ConnectionID = "connection-1"
					i.LimitVersion, i.Points, i.PriceVersion, i.MonthStart = 0, 0, "", time.Time{}
				}
				if managed {
					in.AssetCatalog, err = imageagent.NormalizeAssetCatalog(imageagent.AssetCatalog{
						ProductContext: imageagent.ProductContextRef{ProductID: in.ImageSet.Source.ProductID},
						Assets:         []imageagent.AuthorizedAsset{imageagent.ManagedProductOriginal("source-1", hash, 2, 2)},
					})
					require.NoError(t, err)
					in.ProductContext = in.AssetCatalog.ProductContext
					in.IdempotencyKey, in.Slot.IdempotencyKey = "attempt-key", "slot-key"
					i.CatalogHash = in.AssetCatalog.Manifest.Hash
					in.ImageSet.Source.CatalogHash = i.CatalogHash
					in.ImageSet.Source.ContextKind = imageagent.ImageSourceListing
					in.ImageSet.Source.OwnProduct = true
					in.ImageSet.PerSlotReferences = true
					in.ImageSet.MaxPoints = 0
					in.ImageSet.Route = &imageagent.ImageRouteSelection{BindingID: i.RouteReference, RevisionID: i.ConfigurationVersion}
					in.Slot.Recipe.Quote = imageagent.ImageGenerationQuote{
						Provider: i.Provider, Model: i.Model, Protocol: i.Protocol, Resolution: i.Resolution, Quality: i.Quality,
						RouteReference: i.RouteReference, CredentialReference: i.CredentialReference, ConfigurationVersion: i.ConfigurationVersion,
						BillingMode: i.BillingMode, ConnectionID: i.ConnectionID,
					}
				}
				in.ImageSet.QuoteDigest, err = imageagent.ImageSetQuoteDigest(imageagent.Plan{Set: in.ImageSet, Slots: []imageagent.Slot{in.Slot}})
				require.NoError(t, err)
				i.InputProtocol = imageagent.ImageSetSchema
				i.InputDigest, err = imageagent.ImageSlotGenerationInputDigest(in)
				require.NoError(t, err)
				i.SourceDigest = imageagent.ImageSourceBundleDigest(in.Slot.Recipe.References)
				i.PromptVersion = imageagent.ImageSetSchema
				current, err = imageagent.NewGenerationFact(i)
				require.NoError(t, err)
				if !ownedGRSai {
					reservation := fact.Reservation
					reservation.Fingerprint = current.Fingerprint
					current, err = current.BindReservation(reservation)
					require.NoError(t, err)
				}
				current, _, err = current.BeginDispatch()
				require.NoError(t, err)
				observed := proof
				if ownedGRSai {
					current, err = current.RecordProviderTask(proof.ResponseID, time.Date(2026, 11, 25, 3, 31, 0, 0, time.UTC))
					require.NoError(t, err)
					observed = imageagent.GenerationSuccess{ResponseID: proof.ResponseID, ResultDigest: proof.ResultDigest, ProviderImageCount: 1}.WithResultLocator(proof.ResultURL, "")
				}
				switch mode {
				case "unavailable_locator_set", "changed_unavailable_set":
					observed = proof.WithResultLocator("", "invalid_result")
				case "malformed_locator_set":
					observed = proof.WithResultLocator("not-a-url", "")
				case "private_locator_set":
					observed = proof.WithResultLocator("https://127.0.0.1/secret", "")
				case "oversized_locator_set":
					observed = proof.WithResultLocator("https://output.example/"+strings.Repeat("x", 4096), "")
				}
				current, err = current.RecordSuccess(observed)
				require.NoError(t, err)
				if mode == "changed_set" || mode == "changed_unavailable_set" {
					in.Slot.Recipe.Prompt = "changed purpose"
				}
			case "private":
				current, _ = started.RecordSuccess(proof.WithResultLocator("https://127.0.0.1/secret", ""))
			case "oversized_locator":
				current, _ = started.RecordSuccess(proof.WithResultLocator("https://output.example/"+strings.Repeat("x", 4096), ""))
			case "member":
				in.OrganizationIdentity.MemberID = "other"
			case "catalog":
				in.AssetCatalog.Manifest.Hash = "catalog-v1:" + strings.Repeat("d", 64)
			case "bad_source":
				in.AssetCatalog.Assets = append([]imageagent.AuthorizedAsset(nil), in.AssetCatalog.Assets...)
				in.AssetCatalog.Assets[0].URL = "https://127.0.0.1/private-source"
				in.AssetCatalog.Assets[0].SourceURL = in.AssetCatalog.Assets[0].URL
			case "unknown":
				current, _ = started.MarkUnknown()
			}
			materialize := generationOutputRecovery(func(_ context.Context, raw string) ([]byte, error) {
				calls++
				require.Equal(t, proof.ResultURL, raw)
				if fetchErr := fetchErrors[mode]; fetchErr != nil {
					return nil, fetchErr
				}
				if status := responseStatuses[mode]; status != 0 {
					return httpimage.Download(context.Background(), &http.Client{Transport: outputResponseTransport{status: status}}, raw, 10)
				}
				if mode == "canceled_set" {
					return nil, context.Canceled
				}
				if mode == "oversized_declared" || mode == "oversized_streamed" {
					length := int64(-1)
					if mode == "oversized_declared" {
						length = 11
					}
					return httpimage.Download(context.Background(), &http.Client{Transport: outputBodyLimitTransport{declared: length}}, raw, 10)
				}
				if mode == "fetch_failure" || mode == "fetch_failure_set" {
					return nil, errors.New(raw)
				}
				if mode == "bad_image" || mode == "bad_set" {
					return []byte("not image"), nil
				}
				if mode == "empty_set" {
					return nil, nil
				}
				if mode == "truncated_pixels" {
					truncated := setEncoded.Bytes()[:setEncoded.Len()/2]
					_, width, height, err := httpimage.InspectGeneratedArtifact(truncated)
					require.NoError(t, err, "a valid header alone does not prove usable pixels")
					require.Equal(t, 1024, width)
					require.Equal(t, 1024, height)
					return truncated, nil
				}
				if mode == "image_set" || mode == "grsai_set_native" {
					return setEncoded.Bytes(), nil
				}
				if mode == "wrong_size" || mode == "grsai_set_size" || managed {
					return mismatched.Bytes(), nil
				}
				return encoded.Bytes(), nil
			}, logger)
			before, marshalErr := json.Marshal(current)
			require.NoError(t, marshalErr)
			got, err := materialize(context.Background(), in, current)
			after, marshalErr := json.Marshal(current)
			require.NoError(t, marshalErr)
			require.Equal(t, before, after, "diagnostics cannot change the original success/receipt")
			if mode == "wrong_size" {
				require.Len(t, hook.AllEntries(), 2)
				require.Equal(t, logrus.Fields{"provider": "grsai", "model": "gpt-image-2.5", "expected_width": 1024, "expected_height": 1024, "actual_width": 1254, "actual_height": 1254}, hook.AllEntries()[0].Data)
				require.Equal(t, imageagent.GenerationSucceeded, current.State)
			} else if err == nil {
				require.Empty(t, hook.AllEntries())
			} else {
				require.Len(t, hook.AllEntries(), 1)
			}
			if err != nil {
				entry := hook.LastEntry()
				require.Equal(t, "image_output_recovery_diagnostic", entry.Data["event"])
				require.Len(t, entry.Data["run_id_hash"], 64)
				stage, reason := "validate_input", "validation_error"
				switch mode {
				case "private", "oversized_locator", "unavailable_locator_set", "malformed_locator_set", "private_locator_set", "oversized_locator_set":
					stage = "validate_result"
				case "bad_image", "bad_set", "truncated_pixels", "wrong_size", "empty_set":
					stage, reason = "inspect_result", "invalid_output"
				case "oversized_declared", "oversized_streamed":
					stage, reason = "download_result", "body_too_large"
				case "fetch_failure", "fetch_failure_set":
					stage, reason = "download_result", "transport_error"
				case "canceled_set":
					stage, reason = "download_result", "context_canceled"
				case "dns", "network_timeout":
					stage, reason = "download_result", "dns_error"
				case "certificate":
					stage, reason = "download_result", "tls_certificate_error"
				case "tls":
					stage, reason = "download_result", "tls_error"
				case "deadline":
					stage, reason = "download_result", "deadline_exceeded"
				case "network":
					stage, reason = "download_result", "network_error"
				case "tcp_timeout":
					stage, reason = "download_result", "network_timeout"
				case "invalid_status":
					stage, reason = "download_result", "http_error"
				case "bad_source":
					stage = "validate_source"
				}
				if status := responseStatuses[mode]; status != 0 {
					stage, reason = "download_result", "http_error"
					require.Equal(t, status, entry.Data["http_status"])
				}
				wantFields := 4
				if responseStatuses[mode] != 0 {
					wantFields++
				}
				require.Len(t, entry.Data, wantFields, "diagnostics have an exact safe field set")
				require.Equal(t, stage, entry.Data["stage"])
				require.Equal(t, reason, entry.Data["reason"])
				wire, e := json.Marshal(entry.Data)
				require.NoError(t, e)
				for _, secret := range []string{"signature", "output.example", "source.example", "private diagnostic text", "private-host", "run-1"} {
					require.NotContains(t, string(wire), secret)
				}
			}
			if mode == "valid" || mode == "image_set" || mode == "grsai_set_size" || mode == "grsai_set_native" || managed {
				require.NoError(t, err)
				switch mode {
				case "grsai_set_size", "grsai_managed_original":
					decoded, decodeErr := png.Decode(bytes.NewReader(got.Assets[0].Bytes))
					require.NoError(t, decodeErr)
					require.Equal(t, image.Rect(0, 0, 1024, 1024), decoded.Bounds())
				case "image_set", "grsai_set_native":
					require.Equal(t, setEncoded.Bytes(), got.Assets[0].Bytes)
				default:
					require.Equal(t, encoded.Bytes(), got.Assets[0].Bytes)
				}
				require.Equal(t, "source-1", got.SourceAssetID)
				if managed {
					require.Empty(t, got.Assets[0].SourceURL)
					t.Run("builds_candidate_from_published_result", func(t *testing.T) {
						owner, err := imageagent.ArtifactOwnerKey(in.UserID)
						require.NoError(t, err)
						output := got.Assets[0]
						digest := fmt.Sprintf("%x", sha256.Sum256(output.Bytes))
						objectKey := fmt.Sprintf("image-agent/public/%s/%s/%s/%d/%s/%d/0-%s.png", in.TenantID, owner, in.RunID, in.PlanRevision, got.SlotID, got.Attempt, digest)
						published := imageagent.PublishedSlotOutput{SlotID: got.SlotID, Attempt: got.Attempt, Assets: []imageagent.PublishedAssetRef{{
							ObjectKey: objectKey, SHA256: digest, SizeBytes: int64(len(output.Bytes)), ContentType: output.ContentType,
							Width: output.Width, Height: output.Height, SourceAssetID: got.SourceAssetID, Operations: output.Operations,
							ProviderReceiptID: output.ProviderReceiptID,
						}}}
						executor := imageSetSlotExecutor{builder: imagetools.NewImageSetResultBuilder()}
						result, err := executor.BuildSlotResult(context.Background(), in, published)
						require.NoError(t, err)
						require.Len(t, result.Candidates, 1)
						require.Equal(t, got.SourceAssetID, result.Candidates[0].SourceAssetID)
						require.Equal(t, objectKey, result.Candidates[0].DurableAsset.ObjectKey)
					})
					t.Run("rejects_changed_managed_reference", func(t *testing.T) {
						changed := in
						changed.AssetCatalog.Assets = []imageagent.AuthorizedAsset{
							imageagent.ManagedProductOriginal("source-1", strings.Repeat("b", 64), 2, 2),
						}
						_, err := generationOutputSourceURL(changed, current.Intent, "source-1")
						require.ErrorIs(t, err, imageagent.ErrValidation)
					})
					t.Run("rejects_managed_reference_outside_per_slot_plan", func(t *testing.T) {
						changed := in
						changed.ImageSet = imageagent.CloneImageSetPlan(in.ImageSet)
						changed.ImageSet.PerSlotReferences = false
						_, err := generationOutputSourceURL(changed, current.Intent, "source-1")
						require.ErrorIs(t, err, imageagent.ErrValidation)
					})
				} else {
					require.Equal(t, "https://source.example/original.png", got.Assets[0].SourceURL)
				}
				wire, e := json.Marshal(got)
				require.NoError(t, e)
				require.NotContains(t, string(wire), "signature=private")
			} else {
				require.Error(t, err)
				require.NotContains(t, err.Error(), "signature")
				require.Empty(t, got.Assets)
			}
			if mode == "bad_set" || mode == "truncated_pixels" || mode == "wrong_size" || mode == "empty_set" || mode == "oversized_declared" || mode == "oversized_streamed" || mode == "forbidden_set" || mode == "gone_set" || mode == "unavailable_locator_set" || mode == "malformed_locator_set" || mode == "private_locator_set" || mode == "oversized_locator_set" {
				require.ErrorIs(t, err, imageagent.ErrInvalidGeneratedOutput)
			} else if mode != "bad_image" {
				require.NotErrorIs(t, err, imageagent.ErrInvalidGeneratedOutput)
			}
			if mode == "valid" || mode == "image_set" || mode == "grsai_set_size" || mode == "grsai_set_native" || managed || mode == "bad_image" || mode == "fetch_failure" || mode == "bad_set" || mode == "truncated_pixels" || mode == "wrong_size" || mode == "empty_set" || mode == "oversized_declared" || mode == "oversized_streamed" || mode == "fetch_failure_set" || responseStatuses[mode] != 0 || mode == "canceled_set" || fetchErrors[mode] != nil {
				require.Equal(t, 1, calls)
			} else {
				require.Zero(t, calls)
			}
		})
	}
}
