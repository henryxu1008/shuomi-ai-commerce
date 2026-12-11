package draft

import (
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/offlinepackage"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/publishing"
)

func TestSanitizeDraftPayloadSensitiveContentPreservesAuthorizedBrandFromExplicitValues(t *testing.T) {
	t.Parallel()

	pkg := &offlinepackage.Package{
		ProductAttributes: []offlinepackage.Attribute{
			{Name: "Material Detail", Value: "Amazon Basics acrylic"},
		},
		DraftPayload: &offlinepackage.RequestDraft{
			MultiLanguageNameList: []offlinepackage.LocalizedText{{Language: "en", Name: "Amazon Basics Wireless Mouse"}},
			MultiLanguageDescList: []offlinepackage.LocalizedText{{Language: "en", Name: "Amazon Basics office mouse"}},
			ProductAttributeList:  []offlinepackage.Attribute{{Name: "Material Detail", Value: "Amazon Basics acrylic"}},
			SKCList: []offlinepackage.SKCRequestDraft{{
				SkcName:               "Amazon Basics Blue",
				MultiLanguageNameList: []offlinepackage.LocalizedText{{Language: "en", Name: "Amazon Basics Blue"}},
			}},
		},
	}

	input := publishing.DisplayTextCleanupInput{Words: publishing.DefaultDisplayTextWords(),
		BrandEnabled: true,
		BrandName:    "Amazon Basics",
		BrandNameEn:  "Amazon Basics",
	}

	changed := sanitizeLocalDraft(pkg, input)
	if changed {
		t.Fatalf("changed = true, want authorized brand preserved without cleanup")
	}
	if pkg.DraftPayload.SKCList[0].SkcName != "Amazon Basics Blue" {
		t.Fatalf("SkcName = %q, want authorized brand preserved", pkg.DraftPayload.SKCList[0].SkcName)
	}
	if pkg.DraftPayload.ProductAttributeList[0].Value != "Amazon Basics acrylic" {
		t.Fatalf("ProductAttributeList[0].Value = %q, want authorized brand preserved", pkg.DraftPayload.ProductAttributeList[0].Value)
	}
}

func TestSanitizeDraftPayloadPreservesSavedNames(t *testing.T) {
	pkg := &offlinepackage.Package{
		DraftPayload: &offlinepackage.RequestDraft{
			MultiLanguageNameList: []offlinepackage.LocalizedText{{Language: "en", Name: "Amazon Trademark Vase"}},
			MultiLanguageDescList: []offlinepackage.LocalizedText{{Language: "en", Name: "Amazon Trademark vase for home decor."}},
			ProductAttributeList: []offlinepackage.Attribute{
				{Name: "Material Detail", Value: "Amazon Trademark acrylic"},
				{Name: "Length", Value: "12"},
			},
			SKCList: []offlinepackage.SKCRequestDraft{{
				SkcName:               "Amazon Trademark Blue",
				MultiLanguageNameList: []offlinepackage.LocalizedText{{Language: "en", Name: "Amazon Trademark Blue"}},
			}},
		},
	}

	changed := sanitizeLocalDraft(pkg, publishing.DisplayTextCleanupInput{Words: publishing.DefaultDisplayTextWords()})
	if !changed {
		t.Fatal("changed = false, want true")
	}

	if got := findLocalizedText(pkg.DraftPayload.MultiLanguageNameList, "en"); got != "Amazon Trademark Vase" {
		t.Fatalf("product name = %q, want original title", got)
	}
	assertNoSensitivePhrase(t, findLocalizedText(pkg.DraftPayload.MultiLanguageDescList, "en"), "draft description")
	if got := pkg.DraftPayload.SKCList[0].SkcName; got != "Amazon Trademark Blue" {
		t.Fatalf("SKC name = %q, want original title", got)
	}
	if got := pkg.DraftPayload.SKCList[0].MultiLanguageNameList[0].Name; got != "Amazon Trademark Blue" {
		t.Fatalf("SKC localized name = %q, want original title", got)
	}
	assertNoSensitivePhrase(t, pkg.DraftPayload.ProductAttributeList[0].Value, "draft free-text attribute")
	if got := pkg.DraftPayload.ProductAttributeList[1].Value; got != "12" {
		t.Fatalf("structured attribute value = %q, want unchanged", got)
	}
}

func TestSanitizeDraftPayloadSensitiveContent_PreservesAuthorizedBrandFromExplicitValues(t *testing.T) {
	input := publishing.DisplayTextCleanupInput{Words: publishing.DefaultDisplayTextWords(),
		BrandEnabled: true,
		BrandName:    "Amazon Basics",
		BrandNameEn:  "Amazon Basics",
	}
	pkg := &offlinepackage.Package{DraftPayload: &offlinepackage.RequestDraft{
		ProductAttributeList: []offlinepackage.Attribute{{
			Value: "Amazon Basics Trademark acrylic",
		}},
		SKCList: []offlinepackage.SKCRequestDraft{{
			SkcName: "Amazon Basics Trademark Blue",
			MultiLanguageNameList: []offlinepackage.LocalizedText{{
				Language: "en",
				Name:     "Amazon Basics Trademark Blue",
			}},
		}},
	}}

	if !sanitizeLocalDraft(pkg, input) {
		t.Fatal("sensitive content was not sanitized")
	}

	if strings.Contains(strings.ToLower(pkg.DraftPayload.ProductAttributeList[0].Value), "trademark") {
		t.Fatalf("Value = %q, want sensitive phrase removed", pkg.DraftPayload.ProductAttributeList[0].Value)
	}
	if !strings.Contains(strings.ToLower(pkg.DraftPayload.ProductAttributeList[0].Value), "amazon basics") {
		t.Fatalf("Value = %q, want authorized brand preserved", pkg.DraftPayload.ProductAttributeList[0].Value)
	}
	if !strings.Contains(strings.ToLower(pkg.DraftPayload.SKCList[0].SkcName), "amazon basics") {
		t.Fatalf("SKC primary name = %q, want authorized brand preserved", pkg.DraftPayload.SKCList[0].SkcName)
	}
	if !strings.Contains(strings.ToLower(pkg.DraftPayload.SKCList[0].MultiLanguageNameList[0].Name), "amazon basics") {
		t.Fatalf("SKC localized name = %q, want authorized brand preserved", pkg.DraftPayload.SKCList[0].MultiLanguageNameList[0].Name)
	}
}

func TestSanitizeDraftPayloadSensitiveContent_CleansFreeTextAttributes(t *testing.T) {
	pkg := &offlinepackage.Package{DraftPayload: &offlinepackage.RequestDraft{
		MultiLanguageNameList: []offlinepackage.LocalizedText{{
			Language: "en",
			Name:     "Amazon Trademark Vase",
		}},
		MultiLanguageDescList: []offlinepackage.LocalizedText{{
			Language: "en",
			Name:     "Amazon Trademark vase for home decor.",
		}},
		ProductAttributeList: []offlinepackage.Attribute{
			{Value: "Amazon Trademark acrylic"},
			{Value: "12"},
		},
		SKCList: []offlinepackage.SKCRequestDraft{{
			SkcName: "Amazon Trademark Blue",
			MultiLanguageNameList: []offlinepackage.LocalizedText{{
				Language: "en",
				Name:     "Amazon Trademark Blue",
			}},
		}},
	}}

	if !sanitizeLocalDraft(pkg, publishing.DisplayTextCleanupInput{Words: publishing.DefaultDisplayTextWords()}) {
		t.Fatal("sensitive content was not sanitized")
	}

	if got := findLocalizedText(pkg.DraftPayload.MultiLanguageNameList, "en"); got != "Amazon Trademark Vase" {
		t.Fatalf("product name = %q, want original title", got)
	}
	assertNoSensitivePhrase(t, findLocalizedText(pkg.DraftPayload.MultiLanguageDescList, "en"), "submit description")
	assertNoSensitivePhrase(t, pkg.DraftPayload.ProductAttributeList[0].Value, "submit free-text attribute")
	if got := pkg.DraftPayload.ProductAttributeList[1].Value; got != "12" {
		t.Fatalf("structured submit attribute value = %q, want unchanged", got)
	}
}

func findLocalizedText(items []offlinepackage.LocalizedText, language string) string {
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item.Language), language) {
			return strings.TrimSpace(item.Name)
		}
	}
	return ""
}

func assertNoSensitivePhrase(t *testing.T, value string, field string) {
	t.Helper()
	if strings.TrimSpace(value) == "" {
		t.Fatalf("%s is empty after cleanup", field)
	}
	normalized := strings.ToLower(value)
	for _, phrase := range []string{"amazon", "trademark"} {
		if strings.Contains(normalized, phrase) {
			t.Fatalf("%s = %q, want %q removed", field, value, phrase)
		}
	}
}
