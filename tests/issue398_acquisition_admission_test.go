package tests

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const issue398Database = "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database"
const issue398HTTP = "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
const issue605SourceStorage = "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"

func issue398CurrentLeafImporter(importer, target string) bool {
	if importer == "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing" && target == issue398Database {
		return true
	}
	if importer == "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/currentapplication" && target == issue605SourceStorage {
		return true
	}
	if target != issue398HTTP {
		return false
	}
	switch importer {
	case "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing", "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shein", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/currentapplication", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod", "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/sds":
		return true
	}
	return false
}

func issue398AcquisitionAPIViolations(sources []listingKitImageBoundarySource) ([]string, error) {
	// This current-edge register does not exempt directories from the legacy
	// scans. Parse all tracked production text, including other OS/build tags.
	rules := []struct {
		root, target string
		files        map[string][]string
	}{
		{"internal/app/productsourcing", issue398Database, map[string][]string{
			"internal/app/productsourcing/acquisition_initialization.go": {"OpenExistingWritableContext", "Close", "Config"},
			// #735: explicit nonempty owner maintenance; no serving or sibling admission.
			"internal/app/productsourcing/listing_initialization.go": {"OpenExistingWritableContext", "Close", "Config"},
			// #1842: explicit owner-only preparation of retained Shopify channel protection.
			"internal/app/productsourcing/shopify_channel_initialization.go": {"OpenExistingWritableContext", "Close", "Config"},
			// #2352: explicit POD catalog schema preparation by the existing Product owner.
			// Admit only the exact maintenance file and the existing writable-owner leaves, never serving.
			"internal/app/productsourcing/pod_catalog_initialization.go": {"OpenExistingWritableContext", "Close", "Config"},
			// #1075: explicit SHEIN US trial ledger maintenance on the existing database.
			"internal/app/productsourcing/shein_trial_initialization.go": {"OpenExistingWritableContext", "Close", "Config"},
			// #1205: same explicit owner-only maintenance boundary; serving cannot install.
			"internal/app/productsourcing/assessment_initialization.go": {"OpenExistingWritableContext", "Close", "Config"},
			// #1233 frozen native price-column alignment; explicit owner only.
			"internal/app/productsourcing/price_alignment.go":   {"OpenExistingWritableContext", "Close", "Config"},
			"internal/app/productsourcing/retained_research.go": {"OpenExistingWritableContext", "Close", "Config"},
		}},
		// The retired HTTP provider has no admitted APIs, including siblings.
		{"internal/integration/acquisition/a1688", issue398HTTP, nil},
		{"cmd/product-acquisition-init", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", map[string][]string{"cmd/product-acquisition-init/main.go": {"InitializeAcquisitionDatabase", "EnableAcquisitionPlans", "EnableCompletionDrafts", "EnableListing", "PrepareShopifyChannelTrial", "EnableSHEINUSTrialLedger", "EnableResearchAssessments", "AlignAcquisitionPriceSnapshot", "EnableRetainedResearch", "EnablePODCatalog"}}},
		// #637: precise composition and additive explicit initializer; no sibling admission.
		{"internal/app/httpapi/acquisition_plan_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", map[string][]string{"internal/app/httpapi/acquisition_plan_application.go": {"PlanAuthority", "NewAcquisitionPlanService", "AcquisitionPlanService", "CreatePlanInput"}}},
		// #902/#903 frozen plugin design: only the free capture composition and
		// its receipt/authorizer constructors, without charge or initializer APIs.
		{"internal/app/httpapi/amazon_browser_capture_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", map[string][]string{"internal/app/httpapi/amazon_browser_capture_application.go": {"NewAmazonBrowserCapture", "NewAmazonCaptureContextAuthorizer", "AmazonCaptureResult"}}},
		// #399/#561 constructor edges; #605 adds only current Collection publication.
		// #612 frozen full-image design adds only its explicitly authorized read-only receipt constructor.
		{"internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", map[string][]string{"internal/app/httpapi/product_acquisition_application.go": {"NewPublicAcquisition", "NewBrowserAcquisition", "NewBrowserPublicAcquisition", "PublishedAcquisition", "NewPublishedAcquisitionReader", "NewScopedPublishedAcquisitionReader", "NewAcquisitionChargeOwner", "AcquisitionPublicationOption", "WithCollectionPublication"}}},
		// #605 frozen CURRENT helpers: exact files/APIs, all source text, ceiling=8.
		{"internal/app/productsourcing", issue398HTTP, map[string][]string{
			"internal/app/productsourcing/source_media.go": {"InspectGeneratedArtifact", "ValidatePublicHTTPSURL"},
		}},
		{"internal/app/runtime/currentapplication", issue605SourceStorage, map[string][]string{
			"internal/app/runtime/currentapplication/chat_image_storage.go":   {"Uploader", "ResolveCapacityNamespace", "VerifyEmptyCapacityPrefix", "NewKnowledgeClient", "NewUploaderWithOptions", "UploaderOptions", "ArtifactStorageCapabilities", "ArtifactStorageMode"},
			"internal/app/runtime/currentapplication/source_media_storage.go": {"NewClient", "ClientConfig", "NewUploaderWithOptions", "UploaderOptions", "ArtifactStorageCapabilities", "ArtifactStorageMode"},
			// #659 admits namespace verification. #1103 admits only construction of the
			// Knowledge deletion adapter in this composition file.
			"internal/app/runtime/currentapplication/storage_capacity.go": {"ResolveCapacityNamespace", "ResolveSourceMediaCapacityNamespace", "VerifyEmptyCapacityPrefix", "ClientConfig", "NewKnowledgeOriginalDeleter"},
		}},
		{"internal/app/runtime/currentapplication", issue398HTTP, map[string][]string{"internal/app/runtime/currentapplication/source_media_storage.go": {"ValidatePublicHTTPSURL"}}},
		// #31 frozen approved-image contract reuses only these current safe leaves.
		{"internal/app/listing", issue398HTTP, map[string][]string{
			"internal/app/listing/image_probe.go":      {"NewPublicImageHTTPClient", "ValidatePublicHTTPSURL", "Download", "InspectGeneratedArtifact"},
			"internal/app/listing/temu_image_probe.go": {"ValidatePublicHTTPSURL", "Download", "InspectGeneratedArtifact"},
			// #669 reuses the same SSRF-safe leaves for an approved native image.
			"internal/app/listing/tiktok_image_probe.go": {"ValidatePublicHTTPSURL", "Download", "InspectGeneratedArtifact"},
			// #733 frozen Walmart image contract reuses only the same approved URL/byte validation leaves.
			"internal/app/listing/walmart_image_probe.go": {"ValidatePublicHTTPSURL", "Download", "InspectGeneratedArtifact"},
		}},
		{"internal/integration/shein", issue398HTTP, map[string][]string{"internal/integration/shein/official_goods.go": {"ValidatePublicHTTPSURL"}}},
		// #622 frozen design reuses these current SSRF-safe and pure image leaves.
		// Historical ceiling remains eight; all OS/build-tag text and sibling APIs are still checked.
		{"internal/app/pod", issue398HTTP, map[string][]string{
			"internal/app/pod/application.go": {"NewPublicImageHTTPClient"},
			"internal/app/pod/inputs.go":      {"Download", "InspectGeneratedArtifact"},
		}},
		{"internal/integration/sds", issue398HTTP, map[string][]string{"internal/integration/sds/mutations.go": {"InspectGeneratedArtifact"}}},
		// #675 frozen source-only local URL policy; no sibling or download admission.
		{"internal/app/httpapi/collection_source_media.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", map[string][]string{"internal/app/httpapi/collection_source_media.go": {"SourceMedia", "SourceMediaStorage", "IsolatedTrialSourceMediaURLPolicy", "NewIsolatedTrialSourceMediaURLPolicy", "NewShopifyTrialSourceMediaReader"}}},
		// #916 reviewed fixed-publication quote read: exact constructor at the
		// existing Collection composition only; no provider/charge/write admission.
		{"internal/app/httpapi/product_collection_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", map[string][]string{"internal/app/httpapi/product_collection_application.go": {"NewOwnProductWriter", "NewPublishedAcquisitionReader", "NewOwnHistoryReader", "NewCollectionSourceQuoteReader"}}},
		{"internal/app/httpapi/listing_agents.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", map[string][]string{"internal/app/httpapi/listing_agents.go": {"NewExecutionPublicationGateway", "NewTransactionReader"}}},
		{"internal/app/runtime/currentapplication", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", map[string][]string{"internal/app/runtime/currentapplication/source_media_storage.go": {"SourceMediaStorage", "NewIsolatedTrialSourceMediaURLPolicy"}, "internal/app/runtime/currentapplication/runtime.go": {"SourceMediaStorage"}}},
	}
	var violations []string
	for _, source := range sources {
		if !issue30ProductionGoSource(source.path) {
			continue
		}
		path := filepath.ToSlash(source.path)
		for _, rule := range rules {
			if path != rule.root && !strings.HasPrefix(path, rule.root+"/") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, source.text, 0)
			if err != nil {
				return nil, err
			}
			for _, imp := range file.Imports {
				target, err := decodeGoImportPath(imp.Path.Value)
				if err != nil {
					return nil, err
				}
				if !importMatchesPrefix(target, rule.target) {
					continue
				}
				apis, admitted := rule.files[path]
				if !admitted || target != rule.target {
					violations = append(violations, path+" has an unadmitted current import: "+target)
					continue
				}
				alias := filepath.Base(target)
				if imp.Name != nil {
					alias = imp.Name.Name
				}
				if alias == "." || alias == "_" {
					violations = append(violations, path+" obscures an admitted leaf API")
					continue
				}
				ast.Inspect(file, func(node ast.Node) bool {
					selector, ok := node.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					qualifier, ok := selector.X.(*ast.Ident)
					if !ok || qualifier.Name != alias || qualifier.Obj != nil {
						return true
					}
					for _, allowed := range apis {
						if selector.Sel.Name == allowed {
							return true
						}
					}
					violations = append(violations, path+" uses an unadmitted leaf API: "+selector.Sel.Name)
					return true
				})
			}
		}
	}
	return violations, nil
}

func TestIssue398ProducerImportAdmissionRejectsOtherFiles(t *testing.T) {
	root := t.TempDir()
	allowed := map[string]struct{}{}
	for _, name := range []string{"product_acquisition_application.go", "main.go"} {
		path := filepath.Join(root, name)
		allowed[path] = struct{}{}
		require.NoError(t, os.WriteFile(path, []byte(`package fixture; import p "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"; var use = p.NewPublicAcquisition`), 0600))
	}
	for _, name := range []string{"other_http.go", "other_command.go", "main.go.fake.go", "consumer_resource_charges.go"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(`package fixture; import alias "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"; var use = alias.NewPublicAcquisition`), 0600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(root, "browser_capture_application.go"), []byte(`package fixture; import alias "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"; var use = alias.NewBrowserAcquisition`), 0600))
	violations, err := findBannedImportViolations(root, []string{`"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"`}, allowed, true)
	require.NoError(t, err)
	require.Len(t, violations, 5)
}

func TestIssue398CurrentLeafEdgesAreExact(t *testing.T) {
	for _, tc := range []struct {
		importer, target string
		want             bool
	}{
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", issue398Database, true},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/acquisition/a1688", issue398HTTP, false},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing/child", issue398Database, false},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcingfake", issue398Database, false},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", issue398Database + "/child", false},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", issue398HTTP, true},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/acquisition/a1688/child", issue398HTTP, false},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/acquisition/a1688", issue398Database, false},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/worker", issue398HTTP, false},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod", issue398HTTP, true},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod/child", issue398HTTP, false},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/sds", issue398HTTP, true},
		{"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/sdslegacy", issue398HTTP, false},
	} {
		require.Equal(t, tc.want, issue398CurrentLeafImporter(tc.importer, tc.target), "%s -> %s", tc.importer, tc.target)
	}
}

func TestIssue398CurrentLeafAndInitializerAPIGuard(t *testing.T) {
	for _, tc := range []struct {
		name, path, target, symbol string
		want                       bool
	}{
		{"database open", "internal/app/productsourcing/acquisition_initialization.go", issue398Database, "OpenExistingWritableContext", true},
		{"database close", "internal/app/productsourcing/acquisition_initialization.go", issue398Database, "Close", true},
		{"database config", "internal/app/productsourcing/acquisition_initialization.go", issue398Database, "Config", true},
		{"database wrong API", "internal/app/productsourcing/acquisition_initialization.go", issue398Database, "Open", false},
		{"database shared API", "internal/app/productsourcing/acquisition_initialization.go", issue398Database, "OpenShared", false},
		{"database sibling", "internal/app/productsourcing/other.go", issue398Database, "Close", false},
		{"database nested", "internal/app/productsourcing/child/acquisition_initialization.go", issue398Database, "Close", false},
		{"database target subpackage", "internal/app/productsourcing/acquisition_initialization.go", issue398Database + "/child", "Close", false},
		{"supply maintenance open", "internal/app/productsourcing/listing_initialization.go", issue398Database, "OpenExistingWritableContext", true},
		{"supply maintenance close", "internal/app/productsourcing/listing_initialization.go", issue398Database, "Close", true},
		{"supply maintenance config", "internal/app/productsourcing/listing_initialization.go", issue398Database, "Config", true},
		{"supply maintenance wrong API", "internal/app/productsourcing/listing_initialization.go", issue398Database, "OpenShared", false},
		{"supply maintenance nested", "internal/app/productsourcing/child/listing_initialization.go", issue398Database, "Close", false},
		{"Shopify channel maintenance open", "internal/app/productsourcing/shopify_channel_initialization.go", issue398Database, "OpenExistingWritableContext", true},
		{"Shopify channel maintenance cannot share serving connection", "internal/app/productsourcing/shopify_channel_initialization.go", issue398Database, "OpenShared", false},
		{"Shopify channel maintenance sibling", "internal/app/productsourcing/child/shopify_channel_initialization.go", issue398Database, "Close", false},
		{"SHEIN trial maintenance open", "internal/app/productsourcing/shein_trial_initialization.go", issue398Database, "OpenExistingWritableContext", true},
		{"SHEIN trial maintenance close", "internal/app/productsourcing/shein_trial_initialization.go", issue398Database, "Close", true},
		{"SHEIN trial maintenance config", "internal/app/productsourcing/shein_trial_initialization.go", issue398Database, "Config", true},
		{"SHEIN trial maintenance wrong API", "internal/app/productsourcing/shein_trial_initialization.go", issue398Database, "OpenShared", false},
		{"SHEIN trial maintenance nested", "internal/app/productsourcing/child/shein_trial_initialization.go", issue398Database, "OpenExistingWritableContext", false},
		{"POD catalog owner maintenance open", "internal/app/productsourcing/pod_catalog_initialization.go", issue398Database, "OpenExistingWritableContext", true},
		{"POD catalog owner maintenance close", "internal/app/productsourcing/pod_catalog_initialization.go", issue398Database, "Close", true},
		{"POD catalog owner maintenance config", "internal/app/productsourcing/pod_catalog_initialization.go", issue398Database, "Config", true},
		{"POD catalog owner cannot use shared serving DB", "internal/app/productsourcing/pod_catalog_initialization.go", issue398Database, "OpenShared", false},
		{"POD catalog owner cannot use sibling database API", "internal/app/productsourcing/pod_catalog_initialization.go", issue398Database, "Open", false},
		{"POD catalog owner maintenance nested denied", "internal/app/productsourcing/child/pod_catalog_initialization.go", issue398Database, "OpenExistingWritableContext", false},
		{"POD catalog owner maintenance target subpackage denied", "internal/app/productsourcing/pod_catalog_initialization.go", issue398Database + "/child", "Close", false},
		{"assessment maintenance open", "internal/app/productsourcing/assessment_initialization.go", issue398Database, "OpenExistingWritableContext", true},
		{"assessment maintenance wrong API", "internal/app/productsourcing/assessment_initialization.go", issue398Database, "OpenShared", false},
		{"assessment maintenance sibling", "internal/app/productsourcing/child/assessment_initialization.go", issue398Database, "OpenExistingWritableContext", false},
		{"price alignment owner open", "internal/app/productsourcing/price_alignment.go", issue398Database, "OpenExistingWritableContext", true},
		{"retained research owner open", "internal/app/productsourcing/retained_research.go", issue398Database, "OpenExistingWritableContext", true},
		{"price alignment owner wrong API", "internal/app/productsourcing/price_alignment.go", issue398Database, "OpenShared", false},
		{"retained research owner wrong API", "internal/app/productsourcing/retained_research.go", issue398Database, "OpenShared", false},
		{"price alignment owner sibling", "internal/app/productsourcing/child/price_alignment.go", issue398Database, "OpenExistingWritableContext", false},
		{"retained research owner sibling", "internal/app/productsourcing/child/retained_research.go", issue398Database, "OpenExistingWritableContext", false},
		{"source media validator", "internal/app/runtime/currentapplication/source_media_storage.go", issue398HTTP, "ValidatePublicHTTPSURL", true},
		{"source media legacy provider", "internal/app/runtime/currentapplication/source_media_storage.go", issue398HTTP, "NewProductImageDownloader", false},
		{"source media sibling", "internal/app/productsourcing/other.go", issue398HTTP, "ValidatePublicHTTPSURL", false},
		{"probe current reader", "internal/app/listing/image_probe.go", issue398HTTP, "Download", true},
		{"TEMU approved image reader", "internal/app/listing/temu_image_probe.go", issue398HTTP, "Download", true},
		{"TEMU legacy downloader denied", "internal/app/listing/temu_image_probe.go", issue398HTTP, "NewProductImageDownloader", false},
		{"TikTok approved image reader", "internal/app/listing/tiktok_image_probe.go", issue398HTTP, "Download", true},
		{"TikTok legacy downloader denied", "internal/app/listing/tiktok_image_probe.go", issue398HTTP, "NewProductImageDownloader", false},
		{"Walmart approved image reader", "internal/app/listing/walmart_image_probe.go", issue398HTTP, "Download", true},
		{"Walmart legacy downloader denied", "internal/app/listing/walmart_image_probe.go", issue398HTTP, "NewProductImageDownloader", false},
		{"probe sibling", "internal/app/listing/other.go", issue398HTTP, "Download", false},
		{"POD exact image reader", "internal/app/pod/inputs.go", issue398HTTP, "Download", true},
		{"POD legacy API denied", "internal/app/pod/inputs.go", issue398HTTP, "NewProductImageDownloader", false},
		{"POD sibling denied", "internal/app/pod/other.go", issue398HTTP, "Download", false},
		{"SDS exact thumbnail inspection", "internal/integration/sds/mutations.go", issue398HTTP, "InspectGeneratedArtifact", true},
		{"SDS sibling denied", "internal/integration/sds/other.go", issue398HTTP, "InspectGeneratedArtifact", false},
		{"official exact validator", "internal/integration/shein/official_goods.go", issue398HTTP, "ValidatePublicHTTPSURL", true},
		{"official sibling", "internal/integration/shein/other.go", issue398HTTP, "ValidatePublicHTTPSURL", false},
		{"storage current constructor", "internal/app/runtime/currentapplication/source_media_storage.go", issue605SourceStorage, "NewUploaderWithOptions", true},
		{"chat private constructor", "internal/app/runtime/currentapplication/chat_image_storage.go", issue605SourceStorage, "NewUploaderWithOptions", true},
		{"chat uses no public URL", "internal/app/runtime/currentapplication/chat_image_storage.go", issue605SourceStorage, "PublicURL", false},
		{"storage sibling", "internal/app/runtime/currentapplication/other.go", issue605SourceStorage, "NewUploaderWithOptions", false},
		{"storage unadmitted API", "internal/app/runtime/currentapplication/source_media_storage.go", issue605SourceStorage, "Upload", false},
		{"capacity exact namespace identity", "internal/app/runtime/currentapplication/storage_capacity.go", issue605SourceStorage, "ResolveCapacityNamespace", true},
		{"capacity exact empty admission", "internal/app/runtime/currentapplication/storage_capacity.go", issue605SourceStorage, "VerifyEmptyCapacityPrefix", true},
		{"capacity SDK config", "internal/app/runtime/currentapplication/storage_capacity.go", issue605SourceStorage, "ClientConfig", true},
		{"capacity cannot upload", "internal/app/runtime/currentapplication/storage_capacity.go", issue605SourceStorage, "Upload", false},
		{"capacity exact Knowledge deletion constructor", "internal/app/runtime/currentapplication/storage_capacity.go", issue605SourceStorage, "NewKnowledgeOriginalDeleter", true},
		{"source media cannot construct the Knowledge deleter", "internal/app/runtime/currentapplication/source_media_storage.go", issue605SourceStorage, "NewKnowledgeOriginalDeleter", false},
		{"capacity old accountless identity denied", "internal/app/runtime/currentapplication/storage_capacity.go", issue605SourceStorage, "CapacityNamespace", false},
		{"capacity sibling denied", "internal/app/runtime/currentapplication/other.go", issue605SourceStorage, "VerifyEmptyCapacityPrefix", false},
		{"source media cannot consume capacity admission", "internal/app/runtime/currentapplication/source_media_storage.go", issue605SourceStorage, "VerifyEmptyCapacityPrefix", false},
		{"runtime storage port", "internal/app/runtime/currentapplication/source_media_storage.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "SourceMediaStorage", true},
		{"runtime producer forbidden", "internal/app/runtime/currentapplication/config.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewPublicAcquisition", false},
		{"retired HTTP leaf", "internal/integration/acquisition/a1688/public.go", issue398HTTP, "NewPublicImageHTTPClient", false},
		{"HTTP wrong API", "internal/integration/acquisition/a1688/public.go", issue398HTTP, "Fetch", false},
		{"HTTP sibling", "internal/integration/acquisition/a1688/other.go", issue398HTTP, "NewPublicImageHTTPClient", false},
		{"HTTP nested", "internal/integration/acquisition/a1688/child/public.go", issue398HTTP, "NewPublicImageHTTPClient", false},
		{"HTTP target subpackage", "internal/integration/acquisition/a1688/public.go", issue398HTTP + "/child", "NewPublicImageHTTPClient", false},
		{"initializer", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "InitializeAcquisitionDatabase", true},
		{"initializer publish", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "Publish", false},
		{"initializer build", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewPublicAcquisition", false},
		{"initializer sibling", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "InitializeAcquisitionDatabase", false},
		{"plan feature initializer", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableAcquisitionPlans", true},
		{"plan initializer sibling", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableAcquisitionPlans", false},
		{"completion feature initializer", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableCompletionDrafts", true},
		{"completion initializer sibling", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableCompletionDrafts", false},
		{"supply feature initializer", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableListing", true},
		{"supply initializer sibling", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableListing", false},
		{"serving cannot initialize supply", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableListing", false},
		{"shopify channel maintenance", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "PrepareShopifyChannelTrial", true},
		{"shopify channel maintenance sibling", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "PrepareShopifyChannelTrial", false},
		{"serving cannot prepare Shopify channel protection", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "PrepareShopifyChannelTrial", false},
		{"SHEIN trial ledger initializer", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableSHEINUSTrialLedger", true},
		{"SHEIN trial ledger initializer sibling", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableSHEINUSTrialLedger", false},
		{"serving cannot initialize SHEIN trial ledger", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableSHEINUSTrialLedger", false},
		{"assessment initializer", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableResearchAssessments", true},
		{"assessment initializer sibling", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableResearchAssessments", false},
		{"serving cannot initialize assessments", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableResearchAssessments", false},
		{"price alignment CLI", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "AlignAcquisitionPriceSnapshot", true},
		{"POD catalog explicit CLI", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnablePODCatalog", true},
		{"POD catalog CLI sibling denied", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnablePODCatalog", false},
		{"POD catalog CLI target subpackage denied", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing/httpapi", "EnablePODCatalog", false},
		{"serving cannot enable POD catalog", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnablePODCatalog", false},
		{"retained research CLI", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableRetainedResearch", true},
		{"price alignment CLI sibling", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "AlignAcquisitionPriceSnapshot", false},
		{"retained research CLI sibling", "cmd/product-acquisition-init/other.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableRetainedResearch", false},
		{"serving cannot align prices", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "AlignAcquisitionPriceSnapshot", false},
		{"serving cannot install retained research", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "EnableRetainedResearch", false},
		{"plan exact constructor", "internal/app/httpapi/acquisition_plan_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewAcquisitionPlanService", true},
		{"plan cannot open database", "internal/app/httpapi/acquisition_plan_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "InitializeAcquisitionDatabase", false},
		{"initializer target subpackage", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing/httpapi", "InitializeAcquisitionDatabase", false},
		{"module build", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewPublicAcquisition", true},
		{"Amazon capture constructor", "internal/app/httpapi/amazon_browser_capture_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewAmazonBrowserCapture", true},
		{"Amazon capture authorizer", "internal/app/httpapi/amazon_browser_capture_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewAmazonCaptureContextAuthorizer", true},
		{"Amazon capture receipt", "internal/app/httpapi/amazon_browser_capture_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "AmazonCaptureResult", true},
		{"Amazon capture cannot charge", "internal/app/httpapi/amazon_browser_capture_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewAcquisitionChargeOwner", false},
		{"Amazon capture cannot initialize", "internal/app/httpapi/amazon_browser_capture_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "InitializeAcquisitionDatabase", false},
		{"Amazon capture target subpackage", "internal/app/httpapi/amazon_browser_capture_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing/httpapi", "NewAmazonBrowserCapture", false},
		{"Browser module build", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewBrowserAcquisition", true},
		{"module cannot publish", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "Publish", false},
		{"Browser module target subpackage", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing/httpapi", "NewBrowserAcquisition", false},
		{"initializer cannot build Browser", "cmd/product-acquisition-init/main.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewBrowserAcquisition", false},
		{"module exact receipt read", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "PublishedAcquisition", true},
		{"module exact published reader", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewPublishedAcquisitionReader", true},
		{"image module exact scoped receipt reader", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewScopedPublishedAcquisitionReader", true},
		{"Collection cannot consume image scoped constructor", "internal/app/httpapi/product_collection_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewScopedPublishedAcquisitionReader", false},
		{"Collection exact quote reader", "internal/app/httpapi/product_collection_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewCollectionSourceQuoteReader", true},
		{"acquisition cannot consume Collection quote reader", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewCollectionSourceQuoteReader", false},
		{"runtime cannot consume Collection quote reader", "internal/app/runtime/currentapplication/runtime.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewCollectionSourceQuoteReader", false},
		{"quote reader target subpackage denied", "internal/app/httpapi/product_collection_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing/httpapi", "NewCollectionSourceQuoteReader", false},
		{"source module exact fixed Shopify trial reader", "internal/app/httpapi/collection_source_media.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewShopifyTrialSourceMediaReader", true},
		{"runtime cannot construct the fixed Shopify trial reader", "internal/app/runtime/currentapplication/shopify.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewShopifyTrialSourceMediaReader", false},
		{"Shopify trial reader does not permit Product publishing", "internal/app/httpapi/collection_source_media.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewPublicAcquisition", false},
		{"source module exact trial URL policy", "internal/app/httpapi/collection_source_media.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewIsolatedTrialSourceMediaURLPolicy", true},
		{"trial policy cannot reach acquisition module", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewIsolatedTrialSourceMediaURLPolicy", false},
		{"trial policy cannot reach runtime sibling", "internal/app/runtime/currentapplication/runtime.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewIsolatedTrialSourceMediaURLPolicy", false},
		{"module exact charge proof owner", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing", "NewAcquisitionChargeOwner", true},
		{"module target subpackage", "internal/app/httpapi/product_acquisition_application.go", "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing/httpapi", "NewPublicAcquisition", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Alias/function-value form also covers tagged and non-host sources.
			body := fmt.Sprintf("//go:build linux && custom\n\npackage fixture; import leaf %q; var use = leaf.%s", tc.target, tc.symbol)
			violations, err := issue398AcquisitionAPIViolations([]listingKitImageBoundarySource{{path: tc.path, text: body}})
			require.NoError(t, err)
			require.Equal(t, tc.want, len(violations) == 0, "%v", violations)
		})
	}
	for _, alias := range []string{".", "_"} {
		body := fmt.Sprintf("package fixture; import %s %q; var use = Open", alias, issue398Database)
		violations, err := issue398AcquisitionAPIViolations([]listingKitImageBoundarySource{{path: "internal/app/productsourcing/acquisition_initialization.go", text: body}})
		require.NoError(t, err)
		require.NotEmpty(t, violations, "dot/blank imports cannot bypass symbol admission")
		body = fmt.Sprintf("package fixture; import %s %q; var use = NewBrowserAcquisition", alias, "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing")
		violations, err = issue398AcquisitionAPIViolations([]listingKitImageBoundarySource{{path: "internal/app/httpapi/product_acquisition_application.go", text: body}})
		require.NoError(t, err)
		require.NotEmpty(t, violations, "dot/blank imports cannot obscure the Browser constructor")
	}
}

func TestIssue398TrackedCurrentLeafAPIsStayAdmitted(t *testing.T) {
	sources := trackedProductionTextSources(t, []string{"."}, issue30ProductionGoSource)
	violations, err := issue398AcquisitionAPIViolations(sources)
	require.NoError(t, err)
	require.Empty(t, violations)
}

func TestIssue398InitializerWrapperDelegatesAndPropagatesExit(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("PowerShell is required for the operational wrapper behavior test")
	}
	script, err := filepath.Abs(filepath.Join("..", "scripts", "schema", "product-acquisition-init.ps1"))
	require.NoError(t, err)
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	manifest := filepath.Join(t.TempDir(), "private manifest.json")
	for _, code := range []int{0, 37} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			command := fmt.Sprintf("function global:go { $args | ConvertTo-Json -Compress; $global:LASTEXITCODE=%d }; & %s -Config %s -ConfirmEmptyDatabase issue398_empty; exit $LASTEXITCODE", code, quote(script), quote(manifest))
			out, err := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-Command", command).CombinedOutput()
			if code == 0 {
				require.NoError(t, err, string(out))
			} else {
				var exit *exec.ExitError
				require.ErrorAs(t, err, &exit, string(out))
				require.Equal(t, code, exit.ExitCode())
			}
			var args []string
			require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(string(out))), &args), string(out))
			require.Equal(t, []string{"run", "./cmd/product-acquisition-init", "-config", manifest, "-confirm-empty-database", "issue398_empty"}, args)
		})
	}
	command := "function global:go { throw 'must not execute' }; & " + quote(script) + " -Config " + quote(manifest)
	_, err = exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-Command", command).CombinedOutput()
	require.Error(t, err, "confirmation cannot default to an implicit initialization")
}
