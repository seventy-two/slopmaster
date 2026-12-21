package main

import (
	"errors"
	"flag"
	"log"
	"os"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/seventy-two/slopmaster/internal/store"
)

// seedMain is `slopmaster seed`: start a new game with the channel's recent
// chat already counted, so the page isn't empty on launch. Each player's
// messages and characters from the past few days go into their totals (shown
// as their damage in the players bar), but no boss is hit: the game starts
// on the first raid boss and everyone's first boss, with no kills or loot.
// The cursor is left at the end of the log.
func seedMain(dbPath string, in *ingest.Ingester, args []string) {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	days := fs.Int("days", 7, "how many days of chat to count")
	force := fs.Bool("force", false, "seed even if the database already has a game")
	fs.Parse(args)

	st, err := store.OpenStore(dbPath)
	if err != nil {
		log.Fatalf("opening %s: %v", dbPath, err)
	}
	defer st.Close()
	n, err := store.Seed(st, in, time.Now(), time.Duration(*days)*24*time.Hour, *force)
	if err != nil {
		log.Fatalf("seed: %v", err)
	}
	log.Printf("counted %d messages from the past %d days", n, *days)
}

// newSeasonMain makes a fresh database for a new season from the last
// one's (S11): who has joined the page, their sessions (nobody has to log
// in again), bot flags, names and pets carry over; the reading position in
// the message log carries over too, so old chat isn't counted again.
// Everything else starts again, and the old season's final table goes into
// the hall for the Help tab.
//
//	slopmaster newseason -from old.db -to new.db
func newSeasonMain(args []string) {
	fs := flag.NewFlagSet("newseason", flag.ExitOnError)
	from := fs.String("from", "", "the last season's database (read only)")
	to := fs.String("to", "", "the new database to make (must not exist)")
	fs.Parse(args)
	if *from == "" || *to == "" {
		log.Fatal("newseason needs -from and -to")
	}
	if _, err := os.Stat(*to); !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("%s already exists", *to)
	}
	n, err := store.NewSeason(*from, *to, time.Now())
	if err != nil {
		os.Remove(*to)
		log.Fatal(err)
	}
	log.Printf("season %d in %s: %d players carried over", game.Season, *to, n)
}
