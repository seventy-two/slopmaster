package store

import (
	"strings"
	"time"
)

// addEvent records a boss attack, rage or knockout. post: Evelyn says it in
// the channel.
func addEvent(q querier, kind, text string, post bool, at time.Time, who ...string) error {
	return addEventShort(q, kind, text, "", post, at, who...)
}

// addEventShort records an event with a short form for the page's feed
// (the full text is what Evelyn posts). who is the IDs of the players it
// happened to, for their own timeline (Store.Timeline).
func addEventShort(q querier, kind, text, short string, post bool, at time.Time, who ...string) error {
	ids := ""
	if len(who) > 0 {
		ids = "," + strings.Join(who, ",") + ","
	}
	_, err := q.Exec(`INSERT INTO events (kind, text, short, post, at, who) VALUES (?, ?, ?, ?, ?, ?)`, kind, text, short, boolInt(post), at.Unix(), ids)
	return err
}

// News is the events Evelyn should post, after event id `after`.
func (s *Store) News(after int64) ([]EventView, error) {
	return s.events(`WHERE post = 1 AND id > ? ORDER BY id LIMIT 20`, after)
}

// EventView is a boss attack, rage or knockout.
type EventView struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Short string `json:"short,omitempty"` // the page's feed line, if it has one
	At    int64  `json:"at"`
	Mine  bool   `json:"mine,omitempty"` // it happened to the viewer (State only)
	who   string // ",id,id,": who it happened to
}

func (s *Store) events(tail string, args ...any) ([]EventView, error) {
	rows, err := s.db.Query(`SELECT id, kind, text, short, at, who FROM events `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventView{}
	for rows.Next() {
		var e EventView
		if err := rows.Scan(&e.ID, &e.Kind, &e.Text, &e.Short, &e.At, &e.who); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
