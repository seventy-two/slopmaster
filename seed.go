package main

import (
	"flag"
	"log"
	"time"
)

// seedMain is `slopmaster seed`: start a new game with the channel's recent
// chat already counted, so the page isn't empty on launch. Each player's
// messages and characters from the past few days go into their totals (shown
// as their damage in the players bar), but no boss is hit: the game starts
// on the first raid boss and everyone's first boss, with no kills or loot.
// The cursor is left at the end of the log.
func seedMain(dbPath string, in *Ingester, args []string) {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	days := fs.Int("days", 7, "how many days of chat to count")
	force := fs.Bool("force", false, "seed even if the database already has a game")
	fs.Parse(args)

	store, err := OpenStore(dbPath)
	if err != nil {
		log.Fatalf("opening %s: %v", dbPath, err)
	}
	defer store.Close()
	n, err := Seed(store, in, time.Now(), time.Duration(*days)*24*time.Hour, *force)
	if err != nil {
		log.Fatalf("seed: %v", err)
	}
	log.Printf("counted %d messages from the past %d days", n, *days)
}

// Seed counts the messages of the last `back` before now into players'
// totals, without touching any boss.
func Seed(store *Store, in *Ingester, now time.Time, back time.Duration, force bool) (int, error) {
	if _, ok, err := store.Cursor(); err != nil {
		return 0, err
	} else if ok && !force {
		return 0, errAlreadyStarted
	}
	all, cur, err := in.Read(Cursor{}, false)
	if err != nil {
		return 0, err
	}
	from := now.Add(-back)
	tx, err := store.db.Begin()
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
