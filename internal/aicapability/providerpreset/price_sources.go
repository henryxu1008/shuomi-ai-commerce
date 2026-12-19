package providerpreset

// OfficialTextPriceURL is the fixed public source for a billing service.
// A directory name, model supplied by a client, or redirect cannot select it.
func OfficialTextPriceURL(provider string) string {
	switch provider {
	case "deepseek":
		return "https://api-docs.deepseek.com/zh-cn/quick_start/pricing/"
	case "anthropic":
		return "https://platform.claude.com/docs/en/models/overview.md"
	case "google":
		return "https://aistudio.google.com/docs/pricing.md"
	case "volcengine":
		return "https://docs.volcengine.com/docs/zh/ark/model-pricing.md"
	case "moonshot":
		return "https://platform.kimi.com/docs/pricing/chat"
	case "zhipu":
		return "https://docs.bigmodel.cn/cn/guide/start/pricing.md"
	case "minimax":
		return "https://platform.minimax.cn/docs/pricing/overview.md"
	case "siliconflow":
		return "https://www.siliconflow.cn/pricing"
	case "grsai":
		return "https://grsai.com/zh/models"
	case "openrouter":
		return "https://openrouter.ai/api/v1/models"
	}
	return ""
}
