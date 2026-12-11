package draft

import (
	"errors"
	"strings"
	"unicode"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/offlinepackage"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/publishing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/canonical"
)

type localCopy struct {
	Title            string
	Description      string
	TitleDiagnostics *offlinepackage.TitleDiagnostics
	DescriptionError error
}

func buildLocalCopy(product *canonical.Product) localCopy {
	title := strings.TrimSpace(product.Title)
	diagnostics := &offlinepackage.TitleDiagnostics{Source: "canonical_title", SKCBaseTitle: title}
	if title == "" || containsHan(title) {
		title = ""
		diagnostics = &offlinepackage.TitleDiagnostics{Source: "missing_english_title"}
	}
	description, descriptionErr := resolveListingDescription(product)
	return localCopy{
		Title:            title,
		Description:      publishing.SanitizeDisplayText(description, publishing.DisplayTextCleanupInput{Words: publishing.DefaultDisplayTextWords()}),
		TitleDiagnostics: diagnostics,
		DescriptionError: descriptionErr,
	}
}

func containsHan(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func localizedEnglishText(language string, value string) []offlinepackage.LocalizedText {
	language = strings.TrimSpace(language)
	if language == "" {
		language = "en_US"
	}
	return []offlinepackage.LocalizedText{
		{Language: language, Name: value},
		{Language: "en", Name: value},
	}
}

func localizedDescription(language, value string) []offlinepackage.LocalizedText {
	value = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune(` .,'"/+-()`, r) {
			return r
		}
		return ' '
	}, strings.Join(strings.Fields(value), " "))
	return localizedEnglishText(language, strings.TrimSpace(value))
}

var errEnglishDescriptionUnavailable = errors.New("English product description generation failed")

func resolveListingDescription(product *canonical.Product) (string, error) {
	description := strings.Join(strings.Fields(product.Description), " ")
	if description == "" || containsHan(description) {
		return "", errEnglishDescriptionUnavailable
	}
	return description, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
