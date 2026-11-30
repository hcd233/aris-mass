package setup

const (
	arisClientInitTitleSave       = "Save configuration"
	arisClientInitSavingConfig    = "Saving configuration..."
	arisClientNextHintModelExport = "Next: aris model export    # configure models for your agents"

	arisClientSchemeHTTP               = "http"
	arisClientAPIKeyEnv                = "ARIS_API_KEY"
	arisClientInitMissingAPIKeyMessage = "api key is required"
	arisClientInitAPIKeyFailed         = "API key validation failed"
	arisClientInitRetryPrompt          = "Connection failed. Retry?"
	arisClientInitAPIKeyRetryPrompt    = "Retry API key?"
	arisClientInitMaxRetries           = 5
	arisClientInitHostRetryHint        = "Too many failed attempts. Re-run `aris init --host <url>` with a corrected address."
	arisClientInitAPIKeyRetryHint      = "Too many failed attempts. Re-run `aris init` or set ARIS_API_KEY with a valid key."
	arisClientInitDone                 = "Configuration completed"
	arisClientInitConfigFormat         = "Config: %s"
	arisClientInitTitleConnect         = "Connect to server"
	arisClientInitTitleAPIKey          = "Configure API key"
	arisClientInitSteps                = 3
	arisClientInitConnectingFormat     = "Connecting to %s..."
	arisClientInitAPIKeyTitle          = "API key"
	arisClientInitKeepAPIKeyHint       = "press Enter to keep current"
	arisClientInitValidatingKey        = "Validating API key..."
	arisClientInitContinueLabel        = "Continue"
	arisClientInitCancelLabel          = "Cancel"
	arisClientInitHostPrompt           = "Server host"
	arisClientInitHostPlaceholder      = "https://aris.example.com"
	arisClientInitHostSchemeMessage    = "host must start with http:// or https://"
	arisClientInitHostRequiredMessage  = "host is required"
)
