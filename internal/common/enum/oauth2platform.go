package enum

type (
	// Oauth2Platform string 平台
	Oauth2Platform = string
)

const (
	// Oauth2PlatformGithub github user
	Oauth2PlatformGithub Oauth2Platform = "github"

	// Oauth2PlatformGoogle google user
	Oauth2PlatformGoogle Oauth2Platform = "google"
)
