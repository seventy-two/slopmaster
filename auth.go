package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// LinkClaims is what Evelyn's /slop link vouches for: a Discord user and
// when the link stops working.
type LinkClaims struct {
	User    string `json:"u"`
	Name    string `json:"n"`
	Expires int64  `json:"e"`
}

// MaxLinkLife bounds how far ahead a link's expiry may be, whatever it claims.
const MaxLinkLife = time.Hour

// SignLink makes a login link token: base64url(JSON claims) "." base64url(HMAC-SHA256).
// Evelyn has its own copy of this; the two must match.
func SignLink(key []byte, c LinkClaims) string {
	body, _ := json.Marshal(c)
	p := base64.RawURLEncoding.EncodeToString(body)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// VerifyLink checks a login link token and returns its claims.
func VerifyLink(key []byte, token string, now time.Time) (LinkClaims, error) {
	var c LinkClaims
	p, sig, ok := strings.Cut(token, ".")
	if !ok || len(key) == 0 {
		return c, errors.New("bad link")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(p))
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, mac.Sum(nil)) {
		return c, errors.New("bad link")
	}
	body, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil || json.Unmarshal(body, &c) != nil || c.User == "" {
		return c, errors.New("bad link")
	}
	exp := time.Unix(c.Expires, 0)
	if !now.Before(exp) || exp.Sub(now) > MaxLinkLife {
		return c, errors.New("link expired")
	}
	return c, nil
}
