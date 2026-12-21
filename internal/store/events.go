package store

import "time"

// addEvent records a boss attack, rage or knockout. post: Evelyn says it in
// the channel.
func addEvent(q querier, kind, text string, post bool, at time.Time) error {
	return addEventShort(q, kind, text, "", post, at)
}

// addEventShort records an event with a short form for the page's feed
// (the full text is what Evelyn posts).
func addEventShort(q querier, kind, text, short string, post bool, at time.Time) error {
	_, err := q.Exec(`INSERT INTO events (kind, text, short, post, at) VALUES (?, ?, ?, ?, ?)`, kind, text, short, boolInt(post), at.Unix())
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
}

func (s *Store) events(tail string, args ...any) ([]EventView, error) {
	rows, err := s.db.Query(`SELECT id, kind, text, short, at FROM events `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventView{}
	for rows.Next() {
		var e EventView
		if err := rows.Scan(&e.ID, &e.Kind, &e.Text, &e.Short, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
