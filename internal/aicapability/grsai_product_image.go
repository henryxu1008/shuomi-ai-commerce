package aicapability

const (
	GRSaiPlatformImageChannel                  = "grsai-platform-product-image"
	GRSaiImageCountV1                          = "grsai-images-count-v1"
	GRSaiProductImageModel                     = "gpt-image-2.6"
	GRSaiFlareProductImageModel                = "gpt-image-2.5-flare"
	GRSaiProductImageProtocol                  = "grsai-product-image-async-v1"
	GRSaiProductImageBaseURL                   = "https://grsaiapi.com"
	GRSaiProductImageChinaBaseURL              = "https://grsai.dakka.com.cn"
	GRSaiProductImageMaxSourceBytes            = 3 << 20
	GRSaiProductImageProtocolMaximumReferences = 3
)

// GRSaiProductImageReferenceLimit is the admitted application limit for the
// asynchronous enterprise route. A zero limit rejects an unknown model.
func GRSaiProductImageReferenceLimit(model string) int {
	switch model {
	case GRSaiProductImageModel:
		return 1
	case GRSaiFlareProductImageModel:
		return 3
	default:
		return 0
	}
}

func GRSaiProductImageRegion(baseURL string) string {
	switch baseURL {
	case GRSaiProductImageBaseURL:
		return "global"
	case GRSaiProductImageChinaBaseURL:
		return "cn"
	default:
		return ""
	}
}

func ValidProductImageTaskID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, ch := range id {
		if (ch < 'A' || ch > 'Z') && (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '-' && ch != '_' {
			return false
		}
	}
	return true
}
