package store

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// The Season view (Season 3, U14): the scoreboard, the ledger, past
// seasons, raid awards and the bestiary moved out of Help into a tab of
// their own (GET /api/season), and the season's cast (GET /api/cast) for
// the bestiary, the logged-out landing and the feed's boss colours.

// CastView is one boss of the season, as the viewer knows her (U8).
type CastView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Colour  string `json:"colour,omitempty"`
	Blurb   string `json:"blurb,omitempty"`
	History string `json:"history,omitempty"`
	Sprite  string `json:"sprite,omitempty"`
	Anim    string `json:"anim,omitempty"`  // as in BossView
	Scene   string `json:"scene,omitempty"` // as in BossView
	// Met: the viewer has fought her (logged out: anyone has).
	Met bool `json:"met"`
	// Kills is how often the viewer has killed her: their own ladder kills
	// and the raid kills they hit.
	Kills int `json:"kills"`
	// Seen is the variants the viewer has met her as; Art is the picture
	// of each one that has art of its own.
	Seen []game.Variant          `json:"seen,omitempty"`
	Art  map[game.Variant]string `json:"art,omitempty"`
	// Next is the ladder boss (from 1) where the viewer next meets her, if
	// they haven't yet and she's within reach of the pool's order; 0 if not.
	Next int `json:"next,omitempty"`
}

// castMet is what a viewer has seen of the cast: the variants each boss
// (by id) was met as (Normal included) and the kills.
type castMet struct {
	seen  map[string]map[game.Variant]bool
	kills map[string]int
}

func (c castMet) meet(id string, v game.Variant) {
	if c.seen[id] == nil {
		c.seen[id] = map[game.Variant]bool{}
	}
	c.seen[id][v] = true
}

// variantOf reads a variant from a boss's shown name ("Mega-Yuki").
func variantOf(name string) game.Variant {
	for _, vi := range game.Variants {
		if strings.HasPrefix(name, vi.Prefix+"-") {
			return vi.Variant
		}
	}
	return game.Normal
}

// Cast is the season's bosses as user knows them ("" for anyone: met then
// means anyone has met her), in roster order.
func (s *Store) Cast(user string, now time.Time) ([]CastView, error) {
	m := castMet{seen: map[string]map[game.Variant]bool{}, kills: map[string]int{}}
	// Raid bosses: those that have turned up (logged out), or those the
	// viewer hit; kills are the ones they hit that went down (not those that
	// got away).
	q := `SELECT r.idx, r.variant, r.ended IS NOT NULL FROM raids r WHERE r.started <= ?`
	args := []any{now.Unix()}
	if user != "" {
		q = `SELECT r.idx, r.variant, r.ended IS NOT NULL AND NOT EXISTS (SELECT 1 FROM kills k WHERE k.kind = 'raid' AND k.boss_idx = r.idx AND k.outcome IN ('wounded', 'escaped'))
			FROM raids r JOIN raid_dmg d ON d.raid = r.idx AND d.user = ? AND d.dmg > 0`
		args = []any{user}
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var idx int
		var v game.Variant
		var ended bool
		if err := rows.Scan(&idx, &v, &ended); err != nil {
			rows.Close()
			return nil, err
		}
		id := game.Raid(idx).ID
		m.meet(id, v)
		if ended && user != "" {
			m.kills[id]++
		}
	}
	rows.Close()

	// The ladder: every boss up to the one the viewer is on (logged out:
	// up to the furthest anyone has got), and the viewer's own kills.
	var ladder int
	var variant game.Variant
	if user != "" {
		err = s.db.QueryRow(`SELECT ladder, ladder_variant FROM users WHERE id = ?`, user).Scan(&ladder, &variant)
	} else {
		err = s.db.QueryRow(`SELECT COALESCE(MAX(ladder), 0), '' FROM users WHERE messages > 0`).Scan(&ladder, &variant)
	}
	if err != nil {
		return nil, err
	}
	cast := game.Cast()
	for n := 0; n <= ladder; n++ {
		m.meet(game.Ladder(n, 0).ID, game.Normal)
		if len(m.seen) >= len(cast) && n > 0 {
			break // everyone met: the rest only repeats
		}
	}
	if user != "" {
		m.meet(game.Ladder(ladder, 0).ID, variant)
		rows, err := s.db.Query(`SELECT boss_idx, boss FROM kills WHERE kind = 'ladder' AND user = ?`, user)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var idx int
			var name string
			if err := rows.Scan(&idx, &name); err != nil {
				rows.Close()
				return nil, err
			}
			id := game.Ladder(idx, 0).ID
			m.meet(id, variantOf(name))
			m.kills[id]++
		}
		rows.Close()
	}

	out := []CastView{}
	for _, d := range cast {
		c := CastView{ID: d.ID, Name: strings.ReplaceAll(d.Name, "%d", "N"), Title: d.Title, Colour: d.Colour,
			Blurb: d.Blurb, History: d.History, Sprite: BossSprite(d.ID, game.Normal), Anim: BossAnim(d.ID, game.Normal), Scene: BossScene(d.ID, game.Normal), Kills: m.kills[d.ID]}
		c.Met = m.seen[d.ID] != nil
		for _, vi := range game.Variants {
			if !m.seen[d.ID][vi.Variant] {
				continue
			}
			c.Seen = append(c.Seen, vi.Variant)
			if art := BossSprite(d.ID, vi.Variant); art != "" && art != c.Sprite {
				if c.Art == nil {
					c.Art = map[game.Variant]string{}
				}
				c.Art[vi.Variant] = art
			}
		}
		if !c.Met && user != "" {
			for n := ladder + 1; n <= ladder+3*len(cast); n++ {
				if game.Ladder(n, 0).ID == d.ID {
					c.Next = n + 1
					break
				}
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// BoardRow is one player on this season's scoreboard.
type BoardRow struct {
	Name      string `json:"name"`
	Ladder    int    `json:"ladder"` // the ladder boss they're on, from 1
	RaidKills int    `json:"raid_kills"`
	Level     int    `json:"level"`
	Me        bool   `json:"me,omitempty"`
}

// LedgerSource is one source of damage this season.
type LedgerSource struct {
	Name   string `json:"name"`
	Raid   int64  `json:"raid"`
	Ladder int64  `json:"ladder"`
}

// Bought is something bought in the shop and how often.
type Bought struct {
	Name string `json:"name"`
	N    int64  `json:"n"`
}

// LedgerView is the season ledger (M7) as numbers for the Season tab's bars.
type LedgerView struct {
	Sources     []LedgerSource `json:"sources"`
	Msgs        int64          `json:"msgs"`
	Artefacts   int64          `json:"artefacts"`
	CoinsEarned int64          `json:"coins_earned"`
	CoinsSpent  int64          `json:"coins_spent"`
	Forge       int64          `json:"forge"`
	Bought      []Bought       `json:"bought"`
}

// HallRow is one player in a past season's final table.
type HallRow struct {
	Name      string `json:"name"`
	Boss      int    `json:"boss"`
	Level     int    `json:"level"`
	Dealt     int64  `json:"dealt"`
	RaidKills int    `json:"raid_kills"`
	Weapon    string `json:"weapon"`
}

// PastSeason is a finished season: its totals and final table.
type PastSeason struct {
	Season  int       `json:"season"`
	Ended   int64     `json:"ended"`
	Raids   int       `json:"raids"`
	Biggest int64     `json:"biggest"`
	Rows    []HallRow `json:"rows"`
}

// SeasonView is everything the Season tab shows.
type SeasonView struct {
	Season    int          `json:"season"`
	Started   int64        `json:"started"` // when the first raid boss turned up (unix seconds)
	RaidKills int          `json:"raid_kills"`
	Biggest   int64        `json:"biggest"` // the most hit points a killed raid boss had
	Wall      int          `json:"wall"`
	Board     []BoardRow   `json:"board"`
	Ledger    *LedgerView  `json:"ledger,omitempty"` // nil before anything is counted
	Past      []PastSeason `json:"past"`
	// Awards are the newest raid kills with their awards (M2).
	Awards  []KillView  `json:"awards"`
	Cast    []CastView  `json:"cast"`
	Vorpals VorpalsView `json:"vorpals"`
}

// SeasonData reads the Season tab for user ("" logged out).
func (s *Store) SeasonData(user string, now time.Time) (*SeasonView, error) {
	sv := &SeasonView{Season: game.Season, Board: []BoardRow{}, Past: []PastSeason{}}
	var err error
	if sv.RaidKills, sv.Biggest, err = biggestRaid(s.db); err != nil {
		return nil, err
	}
	if err := s.db.QueryRow(`SELECT COALESCE(MIN(started), 0) FROM raids`).Scan(&sv.Started); err != nil {
		return nil, err
	}
	if sv.Wall, err = wallOf(s.db); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT u.id, u.name, u.ladder, u.xp,
		(SELECT COUNT(*) FROM raid_dmg r JOIN raids ON raids.idx = r.raid WHERE r.user = u.id AND r.dmg > 0 AND raids.ended IS NOT NULL)
		FROM users u WHERE u.messages > 0 ORDER BY u.ladder DESC, u.raid_dealt DESC, u.name LIMIT 30`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var r BoardRow
		var xp int64
		if err := rows.Scan(&id, &r.Name, &r.Ladder, &xp, &r.RaidKills); err != nil {
			rows.Close()
			return nil, err
		}
		r.Ladder++
		r.Level = game.Level(xp)
		r.Me = id == user && user != ""
		sv.Board = append(sv.Board, r)
	}
	rows.Close()
	if sv.Ledger, err = s.LedgerData(); err != nil {
		return nil, err
	}
	if sv.Vorpals, err = s.vorpals(user); err != nil {
		return nil, err
	}
	if sv.Past, err = s.pastSeasons(); err != nil {
		return nil, err
	}
	if sv.Awards, err = s.kills(`WHERE k.kind = 'raid' AND k.awards != '[]' ORDER BY k.id DESC LIMIT 12`); err != nil {
		return nil, err
	}
	if sv.Cast, err = s.Cast(user, now); err != nil {
		return nil, err
	}
	return sv, nil
}

// pastSeasons is each finished season, newest first, with its final table.
func (s *Store) pastSeasons() ([]PastSeason, error) {
	out := []PastSeason{}
	rows, err := s.db.Query(`SELECT season, raids, biggest, ended FROM hall_meta ORDER BY season DESC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p PastSeason
		if err := rows.Scan(&p.Season, &p.Raids, &p.Biggest, &p.Ended); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	for i := range out {
		rows, err := s.db.Query(`SELECT name, boss, level, raid_dealt, raid_kills, weapon FROM hall WHERE season = ? ORDER BY rank LIMIT 30`, out[i].Season)
		if err != nil {
			return nil, err
		}
		out[i].Rows = []HallRow{}
		for rows.Next() {
			var h HallRow
			if err := rows.Scan(&h.Name, &h.Boss, &h.Level, &h.Dealt, &h.RaidKills, &h.Weapon); err != nil {
				rows.Close()
				return nil, err
			}
			out[i].Rows = append(out[i].Rows, h)
		}
		rows.Close()
	}
	return out, nil
}

// LedgerData is the season ledger's totals (nil before anything is counted).
func (s *Store) LedgerData() (*LedgerView, error) {
	rows, err := s.db.Query(`SELECT key, SUM(n) FROM ledger GROUP BY key`)
	if err != nil {
		return nil, err
	}
	sum := map[string]int64{}
	for rows.Next() {
		var k string
		var n int64
		if err := rows.Scan(&k, &n); err != nil {
			rows.Close()
			return nil, err
		}
		sum[k] = n
	}
	rows.Close()
	if len(sum) == 0 {
		return nil, nil
	}
	l := &LedgerView{Sources: []LedgerSource{}, Bought: []Bought{}, Msgs: sum["msgs"], Artefacts: sum["artefacts"],
		CoinsEarned: sum["coins:earned"], CoinsSpent: sum["coins:spent"], Forge: sum["forge"]}
	for _, src := range ledgerSources {
		r, ld := sum["raid:"+src.key], sum["ladder:"+src.key]
		if r == 0 && ld == 0 {
			continue
		}
		l.Sources = append(l.Sources, LedgerSource{Name: src.name, Raid: r, Ladder: ld})
	}
	for k, n := range sum {
		if t, ok := strings.CutPrefix(k, "buy:"); ok {
			l.Bought = append(l.Bought, Bought{game.Things[t].Name, n})
		}
	}
	slices.SortFunc(l.Bought, func(a, b Bought) int { return cmp.Or(cmp.Compare(b.N, a.N), cmp.Compare(a.Name, b.Name)) })
	return l, nil
}
