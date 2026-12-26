package jwt_test

import (
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/infrastructure/jwt"
)

type identityOnly struct{}

func (identityOnly) EncodeToken(uint) (string, error) { return "", nil }
func (identityOnly) DecodeToken(string) (uint, error) { return 42, nil }

type decoratedSigner struct{ identityOnly }

func (decoratedSigner) DecodeAccessToken(string) (uint, time.Time, error) {
	return 42, time.Unix(1700000000, 0), nil
}

func TestAccessTokenExpiryThroughDecorator(t *testing.T) {
	t.Parallel()
	id, expires, err := jwt.DecodeAccessToken(decoratedSigner{}, "signed")
	if err != nil || id != 42 || expires.Unix() != 1700000000 {
		t.Fatalf("lost verified expiry %d %v %v", id, expires, err)
	}
	id, expires, err = jwt.DecodeAccessToken(identityOnly{}, "signed")
	if err != nil || id != 42 || !expires.IsZero() {
		t.Fatalf("identity-only signer must have no stream expiry %d %v %v", id, expires, err)
	}
}
