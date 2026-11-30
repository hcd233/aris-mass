// Package jwt JWT
package jwt

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Claims 鉴权结构体
type Claims struct {
	jwt.RegisteredClaims

	UserID uint `json:"user_id"`
}

// TokenSigner JWT token 生成器
type TokenSigner interface {
	EncodeToken(userID uint) (token string, err error)
	DecodeToken(tokenString string) (userID uint, err error)
}

type tokenSigner struct {
	JwtTokenSecret  string
	JwtTokenExpired time.Duration
}

// EncodeToken 生成JWT token
func (s *tokenSigner) EncodeToken(userID uint) (token string, err error) {
	claims := Claims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().UTC().Add(s.JwtTokenExpired)),
			Issuer:    constant.ProjectName,
			Audience:  jwt.ClaimStrings{constant.ProjectName},
		},
	}

	token, err = jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.JwtTokenSecret))
	return
}

// DecodeToken 解析JWT token
func (s *tokenSigner) DecodeToken(tokenString string) (userID uint, err error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ierr.New(ierr.ErrJWTDecode, "unexpected signing method")
		}
		return []byte(s.JwtTokenSecret), nil
	}, jwt.WithIssuer(constant.ProjectName), jwt.WithAudience(constant.ProjectName))
	if err != nil {
		return
	}

	claims, ok := token.Claims.(*Claims)

	if !ok || !token.Valid {
		err = ierr.New(ierr.ErrJWTDecode, "token is invalid")
		return
	}

	userID = claims.UserID
	return
}
