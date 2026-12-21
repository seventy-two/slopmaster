package web

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLinks(t *testing.T) {
	key := []byte("secret")
	now := t0
	tok := SignLink(key, LinkClaims{User: "a", Name: "Ann", Expires: now.Add(15 * time.Minute).Unix()})

	c, err := VerifyLink(key, tok, now)
	require.NoError(t, err)
	assert.Equal(t, "a", c.User)
	assert.Equal(t, "Ann", c.Name)

	_, err = VerifyLink(key, tok, now.Add(16*time.Minute))
	assert.Error(t, err, "expired")
	_, err = VerifyLink([]byte("other"), tok, now)
	assert.Error(t, err, "wrong key")
	_, err = VerifyLink(key, tok+"x", now)
	assert.Error(t, err, "tampered signature")
	_, err = VerifyLink(key, "e30."+strings.Split(tok, ".")[1], now)
	assert.Error(t, err, "tampered claims")
	_, err = VerifyLink(nil, tok, now)
	assert.Error(t, err, "no key")
	far := SignLink(key, LinkClaims{User: "a", Expires: now.Add(48 * time.Hour).Unix()})
	_, err = VerifyLink(key, far, now)
	assert.Error(t, err, "too far ahead")
}

// TestLinkMatchesEvelyn pins the token format: Evelyn's commands/slop test
// expects exactly this token for the same claims.
func TestLinkMatchesEvelyn(t *testing.T) {
	const evelyn = "eyJ1IjoiYSIsIm4iOiJBbm4iLCJlIjoxNzY1MjgxNjAwfQ.tiuOiSRD5r8W4EfH-gD5Idy7Tqtq6rsva8p_pnSU4MY"
	assert.Equal(t, evelyn, SignLink([]byte("secret"), LinkClaims{User: "a", Name: "Ann", Expires: 1765281600}))
	c, err := VerifyLink([]byte("secret"), evelyn, time.Unix(1765281600-60, 0))
	require.NoError(t, err)
	assert.Equal(t, "Ann", c.Name)
}
