package currentapplication

func (c *Config) hasOpenAIPlatformTextProbe() bool {
	return c != nil && c.ModelRoutePricing != nil && c.ModelRoutePricing.OpenAIPlatformTextProbe != nil && c.ModelRoutePricing.OpenAIPlatformTextProbe.Validate()
}
