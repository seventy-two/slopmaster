package store

import (
	"cmp"
	"regexp"
	"slices"

	"github.com/seventy-two/slopmaster/game"
)

// TimelineView is a player's own timeline, newest first (the You tab in
// Recent, 22 Dec 2026).
type TimelineView struct {
	Entries []TimelineEntry `json:"entries"`
	More    bool            `json:"more"` // there are older ones
}

// TimelineEntry is one line of it. Exactly one of Kill, Event and Chat is
// set, or none for things that came from somewhere other than a boss.
type TimelineEntry struct {
	At    int64         `json:"at"`
	Kill  *TimelineKill `json:"kill,omitempty"`
	Event *EventView    `json:"event,omitempty"`
	Chat  *TimelineChat `json:"chat,omitempty"`
	// Source is where Drops came from: the boss, "a lucky find", "the shop"...
	Source string      `json:"source,omitempty"`
	Drops  []DropCount `json:"drops,omitempty"`
}

// TimelineKill is one of the player's own bosses, or a raid boss they hit.
type TimelineKill struct {
	Kind     string           `json:"kind"` // raid or ladder
	Num      int              `json:"num"`  // from 1
	Boss     string           `json:"boss"`
	Outcome  game.RaidOutcome `json:"outcome,omitempty"`
	Done     float64          `json:"done,omitempty"`
	Dmg      int64            `json:"dmg,omitempty"` // the player's on a raid boss
	Finisher bool             `json:"finisher,omitempty"`
	Awards   []string         `json:"awards,omitempty"`
}

// TimelineChat is a run of the player's hits with nothing else between.
// Only recent ones are known (keepHits).
type TimelineChat struct {
	Msgs   int   `json:"msgs"`
	Voice  int   `json:"voice"` // minutes
	Ticks  int   `json:"ticks"` // poison and thorns
	Crits  int   `json:"crits"`
	Vorpal int   `json:"vorpal"`
	Raid   int64 `json:"raid"`
	Ladder int64 `json:"ladder"`
}

// DropCount is a drop, and how many of it came at once.
type DropCount struct {
	Item   string      `json:"item"`
	Kind   game.Kind   `json:"kind"`
	Rarity game.Rarity `json:"rarity"`
	N      int         `json:"n"`
}

// Timeline is the newest n things that happened to a player: their kills,
// raid bosses they hit, every drop, boss attacks on them, revives, Exchange
// sales and their recent hits.
func (s *Store) Timeline(user string, n int) (*TimelineView, error) {
	out := &TimelineView{Entries: []TimelineEntry{}}
	name, err := playerName(s.db, user)
	if err != nil {
		return nil, err
	}
	// One more than asked for from each, to know if there are older ones.
	all, err := s.timelineKills(user, name, n+1)
	if err != nil {
		return nil, err
	}
	if all, err = s.timelineDrops(user, all); err != nil {
		return nil, err
	}
	evs, err := s.timelineEvents(user, name, n+1)
	if err != nil {
		return nil, err
	}
	all = append(all, evs...)
	hits, err := s.timelineHits(user)
	if err != nil {
		return nil, err
	}
	all = append(all, hits...)
	// In the same second, what a hit led to comes after (above) the hit.
	rank := func(e TimelineEntry) int {
		switch {
		case e.Chat != nil:
			return 0
		case e.Event != nil:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(all, func(a, b TimelineEntry) int {
		return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(rank(b), rank(a)))
	})
	for _, e := range all {
		if k := len(out.Entries); e.Chat != nil && k > 0 && out.Entries[k-1].Chat != nil {
			c := out.Entries[k-1].Chat
			c.Msgs += e.Chat.Msgs
			c.Voice += e.Chat.Voice
			c.Ticks += e.Chat.Ticks
			c.Crits += e.Chat.Crits
			c.Vorpal += e.Chat.Vorpal
			c.Raid += e.Chat.Raid
			c.Ladder += e.Chat.Ladder
			continue
		}
		if len(out.Entries) == n {
			out.More = true
			break
		}
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}

func (s *Store) timelineKills(user, name string, n int) ([]TimelineEntry, error) {
	ks, err := s.kills(`WHERE (k.kind = 'ladder' AND k.user = ?)
		OR (k.kind = 'raid' AND EXISTS (SELECT 1 FROM raid_dmg d WHERE d.raid = k.boss_idx AND d.user = ? AND d.dmg > 0))
		ORDER BY k.id DESC LIMIT ?`, user, user, n)
	if err != nil {
		return nil, err
	}
	var out []TimelineEntry
	for _, k := range ks {
		t := &TimelineKill{Kind: k.Kind, Num: k.BossIdx + 1, Boss: k.Boss, Outcome: k.Outcome, Done: k.Done}
		if k.Kind == "raid" {
			if err := s.db.QueryRow(`SELECT dmg FROM raid_dmg WHERE raid = ? AND user = ?`, k.BossIdx, user).Scan(&t.Dmg); err != nil {
				return nil, err
			}
			t.Finisher = k.Finisher == name
			for _, a := range k.Awards {
				if a.Name == name {
					t.Awards = append(t.Awards, a.Award)
				}
			}
		}
		out = append(out, TimelineEntry{At: k.At, Kill: t, Source: k.Boss})
	}
	return out, nil
}

// timelineDrops adds every drop: to the kill it came from, or as an entry
// of its own (one for each place and moment).
func (s *Store) timelineDrops(user string, entries []TimelineEntry) ([]TimelineEntry, error) {
	type from struct {
		source string
		at     int64
	}
	idx := map[from]int{}
	for i, e := range entries {
		idx[from{e.Source, e.At}] = i
	}
	rows, err := s.db.Query(`SELECT source, at, name, kind, rarity, COUNT(*) FROM drops WHERE user = ?
		GROUP BY source, at, name, kind, rarity ORDER BY at DESC, rarity DESC, MIN(id)`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f from
		var d DropCount
		if err := rows.Scan(&f.source, &f.at, &d.Item, &d.Kind, &d.Rarity, &d.N); err != nil {
			return nil, err
		}
		i, ok := idx[f]
		if !ok {
			i = len(entries)
			idx[f] = i
			entries = append(entries, TimelineEntry{At: f.at, Source: f.source})
		}
		entries[i].Drops = append(entries[i].Drops, d)
	}
	return entries, rows.Err()
}

func (s *Store) timelineEvents(user, name string, n int) ([]TimelineEntry, error) {
	// Events from before `who` was kept count if they name the player.
	evs, err := s.events(`WHERE instr(who, ',' || ? || ',') > 0 OR (who = '' AND instr(text, ?) > 0) ORDER BY id DESC LIMIT ?`, user, name, n)
	if err != nil {
		return nil, err
	}
	whole := regexp.MustCompile(`(^|[^\pL\pN])` + regexp.QuoteMeta(name) + `($|[^\pL\pN])`)
	var out []TimelineEntry
	for _, e := range evs {
		if e.who == "" && !whole.MatchString(e.Text) {
			continue // part of someone else's name
		}
		out = append(out, TimelineEntry{At: e.At, Event: &e})
	}
	return out, nil
}

func (s *Store) timelineHits(user string) ([]TimelineEntry, error) {
	rows, err := s.db.Query(`SELECT kind, raid, ladder, crit, vorpal, at FROM hits WHERE user = ? ORDER BY id DESC`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimelineEntry
	for rows.Next() {
		var kind string
		var at int64
		c := &TimelineChat{}
		if err := rows.Scan(&kind, &c.Raid, &c.Ladder, &c.Crits, &c.Vorpal, &at); err != nil {
			return nil, err
		}
		switch kind {
		case "hit":
			c.Msgs = 1
		case "voice":
			c.Voice = 1
		default:
			c.Ticks = 1
		}
		out = append(out, TimelineEntry{At: at, Chat: c})
	}
	return out, rows.Err()
}
