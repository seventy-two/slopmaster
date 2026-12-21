package store

import (
	"database/sql"
	"errors"

	"github.com/seventy-two/slopmaster/internal/help"
)

// TouchUser records a player and their latest name.
func (s *Store) TouchUser(id, name string) error {
	return touchUser(s.db, id, name)
}

func touchUser(q querier, id, name string) error {
	_, err := q.Exec(`INSERT INTO users (id, name) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET name = excluded.name`, id, name)
	return err
}

// Join marks a player as having opened their page (with a link from /slop).
func (s *Store) Join(id, name string) error {
	if err := touchUser(s.db, id, name); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE users SET joined = 1 WHERE id = ?`, id)
	return err
}

func playerName(q querier, user string) (string, error) {
	var name string
	err := q.QueryRow(`SELECT name FROM users WHERE id = ?`, user).Scan(&name)
	return name, err
}

func addCoins(q querier, user string, n int64) error {
	_, err := q.Exec(`UPDATE users SET slopcoin = slopcoin + ? WHERE id = ?`, n, user)
	return err
}

// pay takes slopcoin from a player, refusing if they haven't enough.
func (s *Store) pay(tx *sql.Tx, user string, n int64) error {
	var coins int64
	if err := tx.QueryRow(`SELECT slopcoin FROM users WHERE id = ?`, user).Scan(&coins); err != nil {
		return err
	}
	if coins < n {
		return refuse("That's %s slopcoin; you have %s.", help.Commas(n), help.Commas(coins))
	}
	_, err := tx.Exec(`UPDATE users SET slopcoin = slopcoin - ? WHERE id = ?`, n, user)
	return err
}

// isQuiet says whether a player is left out of Discord posts: a bot, or
// someone on autopilot who has never opened the page (16 Dec 2026, the
// user: they're only mentioned for Mythic+ raid loot). "" is quiet.
func isQuiet(q querier, user string) (bool, error) {
	if user == "" {
		return true, nil
	}
	var bot, joined bool
	err := q.QueryRow(`SELECT bot, joined FROM users WHERE id = ?`, user).Scan(&bot, &joined)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return bot || !joined, err
}
