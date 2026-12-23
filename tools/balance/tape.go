package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
)

// Tape is one busy player's chat with everything personal left out: when
// they sent something and how many characters of it counted. The words, the
// names and the IDs stay on the server. Tapes still aren't committed.
type Tape struct {
	Player string `json:"player"` // "1" is the busiest
	Beats  []Beat `json:"beats"`
}

// Beat is one counted message or voice tick.
type Beat struct {
	At    int64 `json:"at"` // seconds since the tape began
	Chars int   `json:"c"`
	Reply bool  `json:"r,omitempty"`
	Voice bool  `json:"v,omitempty"`
}

// tapeMain is `balance tape`: read evelyn's message log by the game's own
// rules (spam and pastes dropped) and write the busiest people's tapes.
func tapeMain(args []string) {
	fs := flag.NewFlagSet("tape", flag.ExitOnError)
	path := fs.String("log", "", "evelyn's message log")
	guild := fs.String("guild", "", "the Discord server's ID")
	bots := fs.String("bots", "", "bot user IDs to leave out, comma separated")
	days := fs.Int("days", 14, "how far back to go")
	top := fs.Int("top", 5, "how many players")
	most := fs.Int("max", 2500, "each player's newest messages, at most")
	out := fs.String("out", "tapes.json", "where to write them")
	fs.Parse(args)

	in := &ingest.Ingester{Path: *path, GuildID: *guild, Bots: map[string]bool{}}
	hits, _, err := in.Read(ingest.Cursor{}, false)
	if err != nil {
		log.Fatal(err)
	}
	from := time.Now().AddDate(0, 0, -*days)
	by := map[string][]ingest.Hit{}
	for _, h := range hits {
		if h.At.After(from) && !strings.Contains(","+*bots+",", ","+h.UserID+",") {
			by[h.UserID] = append(by[h.UserID], h)
		}
	}
	said := func(hs []ingest.Hit) (n int) {
		for _, h := range hs {
			if !h.Voice {
				n++
			}
		}
		return n
	}
	var all [][]ingest.Hit
	for _, hs := range by {
		all = append(all, hs)
	}
	slices.SortFunc(all, func(a, b []ingest.Hit) int { return said(b) - said(a) })
	var tapes []Tape
	for i, hs := range all[:min(*top, len(all))] {
		for said(hs) > *most {
			hs = hs[1:]
		}
		t := Tape{Player: string(rune('1' + i))}
		for _, h := range hs {
			t.Beats = append(t.Beats, Beat{h.At.Unix() - hs[0].At.Unix(), h.Chars, h.Reply, h.Voice})
		}
		tapes = append(tapes, t)
		log.Printf("player %s: %d messages, %d voice ticks, %.1f days", t.Player, said(hs), len(hs)-said(hs), float64(t.Beats[len(t.Beats)-1].At)/86400)
	}
	b, err := json.Marshal(tapes)
	if err == nil {
		err = os.WriteFile(*out, b, 0o600)
	}
	if err != nil {
		log.Fatal(err)
	}
}
