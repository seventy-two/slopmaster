package store

import (
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
)

// Seed counts the messages of the last `back` before now into players'
// totals, without touching any boss.
func Seed(s *Store, in *ingest.Ingester, now time.Time, back time.Duration, force bool) (int, error) {
	if _, ok, err := s.Cursor(); err != nil {
		return 0, err
	} else if ok && !force {
		return 0, errAlreadyStarted
	}
	all, cur, err := in.Read(ingest.Cursor{}, false)
	if err != nil {
		return 0, err
	}
	from := now.Add(-back)
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n := 0
	for _, h := range all {
		if h.At.Before(from) || h.At.After(now) {
			continue
		}
		if err := touchUser(tx, h.UserID, h.Name); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`UPDATE users SET raid_dealt = raid_dealt + ?, dealt = dealt + ?, messages = messages + 1 WHERE id = ?`,
			h.Chars, h.Chars, h.UserID); err != nil {
			return 0, err
		}
		n++
	}
	if err := setCursor(tx, cur); err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

type seedError string

func (e seedError) Error() string { return string(e) }

const errAlreadyStarted = seedError("the database already has a game (use -force to seed anyway)")
