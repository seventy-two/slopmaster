package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"
)

// SessionLife is how long a login lasts.
const SessionLife = 90 * 24 * time.Hour

// NewSession makes a login for a player and returns its secret token.
func (s *Store) NewSession(user string, now time.Time) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	_, err := s.db.Exec(`INSERT INTO sessions (hash, user, expires) VALUES (?, ?, ?)`,
		hashToken(token), user, now.Add(SessionLife).Unix())
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(`DELETE FROM sessions WHERE expires < ?`, now.Unix())
	return token, err
}

// SessionUser is the player a session token belongs to, or "" if none.
func (s *Store) SessionUser(token string, now time.Time) (string, error) {
	if token == "" {
		return "", nil
	}
	var user string
	err := s.db.QueryRow(`SELECT user FROM sessions WHERE hash = ? AND expires > ?`, hashToken(token), now.Unix()).Scan(&user)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return user, err
}

// EndSession logs a session out.
func (s *Store) EndSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE hash = ?`, hashToken(token))
	return err
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}
