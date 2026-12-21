package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
	_ "modernc.org/sqlite"
)

// keepHits is how many recent hits are kept for the page's feed.
const keepHits = 200

// keepFinds is how long lucky finds are kept; findsShown how far back the
// You panel lists them.
const (
	keepFinds  = 24 * time.Hour
	findsShown = 30 * time.Minute
)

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
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrating: %w", err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO raids (idx, started, clock_start) VALUES (0, ?, ?)`, time.Now().Unix(), time.Now().Unix()); err != nil {
		db.Close()
		return nil, err
	}
	st := &Store{db: db}
	if err := rollMissingTraits(db); err != nil {
		db.Close()
		return nil, err
	}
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
func (s *Store) Cursor() (ingest.Cursor, bool, error) {
	v, ok, err := getMeta(s.db, "cursor")
	if err != nil || !ok {
		return ingest.Cursor{}, false, err
	}
	var c ingest.Cursor
	err = json.Unmarshal([]byte(v), &c)
	return c, true, err
}

func setCursor(q querier, c ingest.Cursor) error {
	b, _ := json.Marshal(c)
	return setMeta(q, "cursor", string(b))
}

// SetCursor saves the cursor on its own (the first run, which has no hits).
func (s *Store) SetCursor(c ingest.Cursor) error { return setCursor(s.db, c) }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
