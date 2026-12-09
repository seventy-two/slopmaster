package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/seventy-two/slopmaster/game"
	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	ladder INTEGER NOT NULL DEFAULT 0,     -- current ladder boss
	ladder_dmg INTEGER NOT NULL DEFAULT 0, -- damage on it so far
	dealt INTEGER NOT NULL DEFAULT 0,      -- all ladder damage ever
	messages INTEGER NOT NULL DEFAULT 0,
	crits INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS items (
	id INTEGER PRIMARY KEY,
	user TEXT NOT NULL,
	slot TEXT NOT NULL,
	rarity INTEGER NOT NULL,
	name TEXT NOT NULL,
	affixes TEXT NOT NULL,
	equipped INTEGER NOT NULL DEFAULT 0,
	source TEXT NOT NULL,
	at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS items_user ON items(user);
CREATE TABLE IF NOT EXISTS raids (
	idx INTEGER PRIMARY KEY,
	dmg INTEGER NOT NULL DEFAULT 0,
	started INTEGER NOT NULL,
	ended INTEGER
);
CREATE TABLE IF NOT EXISTS raid_dmg (
	raid INTEGER NOT NULL,
	user TEXT NOT NULL,
	dmg INTEGER NOT NULL,
	PRIMARY KEY (raid, user)
);
CREATE TABLE IF NOT EXISTS kills (
	id INTEGER PRIMARY KEY,
	kind TEXT NOT NULL,       -- raid or ladder
	boss_idx INTEGER NOT NULL,
	boss TEXT NOT NULL,
	user TEXT,                -- ladder kills: whose
	top TEXT NOT NULL,        -- JSON [{name, dmg}]
	drops TEXT NOT NULL,      -- JSON [{name, item, rarity, slot}]
	announce INTEGER NOT NULL,
	at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS hits (
	id INTEGER PRIMARY KEY,
	user TEXT NOT NULL,
	name TEXT NOT NULL,
	raid INTEGER NOT NULL,
	ladder INTEGER NOT NULL,
	crit INTEGER NOT NULL,
	at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	hash TEXT PRIMARY KEY,
	user TEXT NOT NULL,
	expires INTEGER NOT NULL
);
`

// keepHits is how many recent hits are kept for the page's feed.
const keepHits = 200

// Store is the game's state in SQLite.
type Store struct {
	db *sql.DB
}

// OpenStore opens (or creates) the database at path.
func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(on)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; the game is small
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("creating schema: %w", err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO raids (idx, started) VALUES (0, ?)`, time.Now().Unix()); err != nil {
		db.Close()
		return nil, err
	}
	st := &Store{db: db}
	if _, ok, err := getMeta(db, "db_id"); err != nil || !ok {
		b := make([]byte, 8)
		rand.Read(b)
		if err := setMeta(db, "db_id", hex.EncodeToString(b)); err != nil {
			db.Close()
			return nil, err
		}
	}
	return st, nil
}

// DBID names this database: a new (reset) database gets a new one, so
// Evelyn knows to start its kill cursor again.
func (s *Store) DBID() (string, error) {
	v, _, err := getMeta(s.db, "db_id")
	return v, err
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func getMeta(q querier, key string) (string, bool, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func setMeta(q querier, key, value string) error {
	_, err := q.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// querier is a *sql.DB or *sql.Tx.
type querier interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

// Cursor returns where ingesting got to, and whether there is one yet.
func (s *Store) Cursor() (Cursor, bool, error) {
	v, ok, err := getMeta(s.db, "cursor")
	if err != nil || !ok {
		return Cursor{}, false, err
	}
	var c Cursor
	err = json.Unmarshal([]byte(v), &c)
	return c, true, err
}

func setCursor(q querier, c Cursor) error {
	b, _ := json.Marshal(c)
	return setMeta(q, "cursor", string(b))
}

// SetCursor saves the cursor on its own (the first run, which has no hits).
func (s *Store) SetCursor(c Cursor) error { return setCursor(s.db, c) }

// TouchUser records a player and their latest name.
func (s *Store) TouchUser(id, name string) error {
	return touchUser(s.db, id, name)
}

func touchUser(q querier, id, name string) error {
	_, err := q.Exec(`INSERT INTO users (id, name) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET name = excluded.name`, id, name)
	return err
}

// gear is a player's equipped items.
func gear(q querier, user string) ([]game.Item, error) {
	return items(q, `WHERE user = ? AND equipped = 1`, user)
}

func items(q querier, where string, args ...any) ([]game.Item, error) {
	rows, err := q.Query(`SELECT id, slot, rarity, name, affixes FROM items `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []game.Item
	for rows.Next() {
		var it game.Item
		var affixes string
		if err := rows.Scan(&it.ID, &it.Slot, &it.Rarity, &it.Name, &affixes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(affixes), &it.Affixes); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func addItem(q querier, user string, it game.Item, source string, at time.Time) (int64, error) {
	affixes := it.Affixes
	if affixes == nil {
		affixes = []game.Affix{}
	}
	b, _ := json.Marshal(affixes)
	res, err := q.Exec(`INSERT INTO items (user, slot, rarity, name, affixes, source, at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		user, it.Slot, it.Rarity, it.Name, string(b), source, at.Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ErrNotYours is returned for an item that isn't the player's.
var ErrNotYours = errors.New("no such item")

// Equip puts on one of the player's items, taking off whatever was in its slot.
func (s *Store) Equip(user string, itemID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var slot string
	err = tx.QueryRow(`SELECT slot FROM items WHERE id = ? AND user = ?`, itemID, user).Scan(&slot)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotYours
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE items SET equipped = 0 WHERE user = ? AND slot = ?`, user, slot); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE items SET equipped = 1 WHERE id = ?`, itemID); err != nil {
		return err
	}
	return tx.Commit()
}

// Unequip takes off whatever the player wears in a slot.
func (s *Store) Unequip(user string, slot game.Slot) error {
	_, err := s.db.Exec(`UPDATE items SET equipped = 0 WHERE user = ? AND slot = ?`, user, slot)
	return err
}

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

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
