package store

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/seventy-two/slopmaster/game"
)

// TimelineView is a player's own timeline, newest first (the You tab in
// Recent, 22 Dec 2026).
type TimelineView struct {
	Entries []TimelineEntry `json:"entries"`
	More    bool            `json:"more"` // there are older ones
}

// TimelineEntry is one line of it. At most one of Kill, Event and Hour is
// set; none for things that came from somewhere other than a boss.
type TimelineEntry struct {
	At    int64         `json:"at"`
	Kill  *TimelineKill `json:"kill,omitempty"`
	Event *EventView    `json:"event,omitempty"`
	Hour  *TimelineHour `json:"hour,omitempty"`
	// Source is where Drops came from: the boss, "a lucky find", "the shop"...
	Source string      `json:"source,omitempty"`
	Drops  []DropCount `json:"drops,omitempty"`
}

// TimelineKill is one of the player's own bosses, or a raid boss that gave
// them loot (nothing else about raids is shown: 22 Dec 2026, the user).
type TimelineKill struct {
	Kind string `json:"kind"` // raid or ladder
	Num  int    `json:"num"`  // from 1
	Boss string `json:"boss"`
}

// TimelineHour is the player's raid damage in one clock hour, poison,
// Thorns and voice included.
type TimelineHour struct {
	From  int64 `json:"from"` // when it began, unix seconds
	Raid  int64 `json:"raid"`
	Msgs  int   `json:"msgs"`
	Crits int   `json:"crits"`
}

// DropCount is a drop, and how many of it came at once.
type DropCount struct {
	Item   string      `json:"item"`
	Kind   game.Kind   `json:"kind"`
	Rarity game.Rarity `json:"rarity"`
	N      int         `json:"n"`
	// Thing or Gun is what it is, for its picture; found from its name, as
	// drops keep no more than that.
	Thing string `json:"thing,omitempty"`
	Gun   string `json:"gun,omitempty"`
}

// thingNamed is each thing's id by its name.
var thingNamed = func() map[string]string {
	m := map[string]string{}
	for id, t := range game.Things {
		m[t.Name] = id
	}
	return m
}()

// picture fills in what a drop is from its name.
func (d *DropCount) picture() {
	if d.Kind != game.KindWeapon {
		d.Thing = thingNamed[d.Item]
		return
	}
	for _, g := range game.Guns {
		if strings.Contains(d.Item, g) {
			d.Gun = g
			return
		}
	}
}

// Timeline is the newest n things that happened to a player: their own
// kills, every drop, Exchange sales, and their raid damage an hour at a time.
func (s *Store) Timeline(user string, n int) (*TimelineView, error) {
	out := &TimelineView{Entries: []TimelineEntry{}}
	name, err := playerName(s.db, user)
	if err != nil {
		return nil, err
	}
	// One more than asked for from each, to know if there are older ones.
	all, err := s.timelineKills(user, n+1)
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
	hours, err := s.timelineHours(user, n+1)
	if err != nil {
		return nil, err
	}
	all = append(all, hours...)
	slices.SortStableFunc(all, func(a, b TimelineEntry) int { return cmp.Compare(b.At, a.At) })
	for _, e := range all {
		if e.Kill != nil && e.Kill.Kind == "raid" && e.Drops == nil {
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

func (s *Store) timelineKills(user string, n int) ([]TimelineEntry, error) {
	ks, err := s.kills(`WHERE (k.kind = 'ladder' AND k.user = ?)
		OR (k.kind = 'raid' AND EXISTS (SELECT 1 FROM raid_dmg d WHERE d.raid = k.boss_idx AND d.user = ? AND d.dmg > 0))
		ORDER BY k.id DESC LIMIT ?`, user, user, n)
	if err != nil {
		return nil, err
	}
	var out []TimelineEntry
	for _, k := range ks {
		t := &TimelineKill{Kind: k.Kind, Num: k.BossIdx + 1, Boss: k.Boss}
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
		d.picture()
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

// timelineEvents is the player's Exchange sales and purchases; boss attacks,
// knockouts and revives are raid news, left to Everyone.
func (s *Store) timelineEvents(user, name string, n int) ([]TimelineEntry, error) {
	// Events from before `who` was kept count if they name the player.
	evs, err := s.events(`WHERE kind = 'exchange' AND (instr(who, ',' || ? || ',') > 0 OR (who = '' AND instr(text, ?) > 0)) ORDER BY id DESC LIMIT ?`, user, name, n)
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

// timelineHours is the player's raid damage by the hour. Each sorts at its
// hour's end, above what happened during it.
func (s *Store) timelineHours(user string, n int) ([]TimelineEntry, error) {
	rows, err := s.db.Query(`SELECT hour, raid, msgs, crits FROM hourly WHERE user = ? AND raid > 0 ORDER BY hour DESC LIMIT ?`, user, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimelineEntry
	for rows.Next() {
		h := &TimelineHour{}
		if err := rows.Scan(&h.From, &h.Raid, &h.Msgs, &h.Crits); err != nil {
			return nil, err
		}
		out = append(out, TimelineEntry{At: h.From + 3599, Hour: h})
	}
	return out, rows.Err()
}
