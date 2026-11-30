// Package vo OAuth2 域值对象
package vo

import "github.com/hcd233/aris-mass/internal/common/enum"

// OAuthProvider OAuth2 平台类型值对象
type OAuthProvider string

// 平台常量
var (
	OAuthProviderGithub = OAuthProvider(enum.Oauth2PlatformGithub)
	OAuthProviderGoogle = OAuthProvider(enum.Oauth2PlatformGoogle)
)

// String 返回字符串形态
func (p OAuthProvider) String() string { return string(p) }

// IsValid 判断是否为支持的平台
func (p OAuthProvider) IsValid() bool {
	return p == OAuthProviderGithub || p == OAuthProviderGoogle
}
