package status

const (
	clientUISectionProviders             = "Providers"
	clientUIStatusProvidersLabel         = "agent configs"
	clientUIStatusProvidersMissingPrefix = " · missing: "
	clientUIStatusProvidersNoneHint      = "none configured — run aris model export"

	arisClientJSONIndent = "  "

	clientUIRowIndent      = "  "
	clientUISeparatorComma = ", "
	clientUIMaskPrefix     = "••••"

	clientUIStatusTitle          = "aris status"
	clientUIStatusChecking       = "Checking status..."
	clientUISectionServer        = "Server"
	clientUISectionAuth          = "Auth"
	clientUIStatusNotInitialized = "not initialized"
	clientUIStatusRunInitHint    = "run `aris init` to configure"
	clientUIStatusNotConfigured  = "not configured"
	clientUIStatusKeyValid       = "API key valid"
	clientUIStatusKeyInvalid     = "API key invalid"
)
