package store

import (
	"strings"
	"time"
)

// The season ledger (the Season 2 review, M7, the user's yes): running
// totals for each player and day (UTC), so a review can say how much damage
// Vorpal did over a season or what people buy. The hits table keeps only
// the newest 200. Keys:
//
//	msgs                      counted messages
//	raid:<source>, ladder:<source>  damage: direct, crit, echo, vorpal,
//	                          megavorpal and thunder (raid) (both in vorpal
//	                          until 22 Dec 2026), rally (raid),
//	                          poison, thorns (raid), voice
//	artefacts                 artefacts used
//	coins:earned, coins:spent slopcoin
//	buy:<thing>               things bought in the shop
//	forge                     power-ups made in the Forge
//
// Bots are counted too (they're part of the game's damage).

// ledger adds key/amount pairs to a player's line for the day (zeros are
// skipped).
func ledger(q querier, user string, at time.Time, kv ...any) error {
	day := dealDay(at)
	var own []sourceDmg
	for i := 0; i+1 < len(kv); i += 2 {
		key := kv[i].(string)
		var n int64
		switch v := kv[i+1].(type) {
		case int64:
			n = v
		case int:
			n = int64(v)
		}
		if n == 0 {
			continue
		}
		if _, err := q.Exec(`INSERT INTO ledger (day, user, key, n) VALUES (?, ?, ?, ?)
			ON CONFLICT(day, user, key) DO UPDATE SET n = n + excluded.n`, day, user, key, n); err != nil {
			return err
		}
		if src, ok := strings.CutPrefix(key, "ladder:"); ok {
			own = append(own, sourceDmg{src, n})
		}
	}
	if len(own) > 0 {
		return bookBossDmg(q, user, own)
	}
	return nil
}

// sourceDmg is an amount of damage and where it came from.
type sourceDmg struct {
	source string
	n      int64
}

// bookBossDmg notes where the damage on a player's current boss came from,
// after a hit on it was dealt. The new part of what's on the boss is shared
// out by the hit's sources, so the rows always add up to the damage on it,
// also when the hit killed a boss and only its overflow is on this one.
func bookBossDmg(q querier, user string, by []sourceDmg) error {
	var ladder int
	var on, booked int64
	if err := q.QueryRow(`SELECT ladder, ladder_dmg FROM users WHERE id = ?`, user).Scan(&ladder, &on); err != nil {
		return err
	}
	if _, err := q.Exec(`DELETE FROM boss_dmg WHERE user = ? AND ladder != ?`, user, ladder); err != nil {
		return err
	}
	if err := q.QueryRow(`SELECT COALESCE(SUM(n), 0) FROM boss_dmg WHERE user = ? AND ladder = ?`, user, ladder).Scan(&booked); err != nil {
		return err
	}
	for _, s := range shareOut(on-booked, by) {
		if _, err := q.Exec(`INSERT INTO boss_dmg (user, ladder, source, n) VALUES (?, ?, ?, ?)
			ON CONFLICT (user, ladder, source) DO UPDATE SET n = n + excluded.n`, user, ladder, s.source, s.n); err != nil {
			return err
		}
	}
	return nil
}

// shareOut splits what a hit did, n, between its sources in proportion, to
// the last point.
func shareOut(n int64, by []sourceDmg) []sourceDmg {
	var total int64
	some := []sourceDmg{}
	for _, s := range by {
		if s.n > 0 {
			some = append(some, s)
			total += s.n
		}
	}
	if n <= 0 || total <= 0 {
		return nil
	}
	left := n
	for i := range some {
		some[i].n = min(left, int64(float64(n)*(float64(some[i].n)/float64(total))))
		left -= some[i].n
	}
	some[len(some)-1].n += left // the rounding goes on the last
	return some
}

// bookRaidDmg notes where a player's damage on raid boss idx came from, after
// a hit on it was dealt: what's new in their raid_dmg is shared out by the
// hit's sources, so the rows always add up to it, whatever Overheat held
// back or the boss's last hit point cut off. Only the newest boss is kept.
func bookRaidDmg(q querier, idx int, user string, by []sourceDmg) error {
	var fresh int64
	if err := q.QueryRow(`SELECT COALESCE((SELECT dmg FROM raid_dmg WHERE raid = ?1 AND user = ?2), 0)
		- COALESCE((SELECT SUM(n) FROM raid_src WHERE raid = ?1 AND user = ?2), 0)`, idx, user).Scan(&fresh); err != nil {
		return err
	}
	if _, err := q.Exec(`DELETE FROM raid_src WHERE raid < ?`, idx); err != nil {
		return err
	}
	for _, s := range shareOut(fresh, by) {
		if _, err := q.Exec(`INSERT INTO raid_src (raid, user, source, n) VALUES (?, ?, ?, ?)
			ON CONFLICT (raid, user, source) DO UPDATE SET n = n + excluded.n`, idx, user, s.source, s.n); err != nil {
			return err
		}
	}
	return nil
}

// RaidHitter is a player in the raid's Top damage, and where theirs came
// from, biggest first.
type RaidHitter struct {
	TopHit
	Sources []RaidSource `json:"sources"`
}

// RaidSource is one line of a player's raid damage breakdown.
type RaidSource struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	N      int64  `json:"n"`
}

// raidTop is the ten who did most to raid boss idx.
func (s *Store) raidTop(idx int) ([]RaidHitter, error) {
	rows, err := s.db.Query(`SELECT u.name, r.dmg, COALESCE(x.source, ''), COALESCE(x.n, 0) FROM
		(SELECT r.user, r.dmg, u.name FROM raid_dmg r JOIN users u ON u.id = r.user WHERE r.raid = ?1 AND r.dmg > 0 ORDER BY r.dmg DESC, u.name LIMIT 10) r
		JOIN users u ON u.id = r.user LEFT JOIN raid_src x ON x.raid = ?1 AND x.user = r.user
		ORDER BY r.dmg DESC, u.name, r.user, x.n DESC, x.source`, idx)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := sourceNames()
	out := []RaidHitter{}
	for rows.Next() {
		var t TopHit
		var x RaidSource
		if err := rows.Scan(&t.Name, &t.Dmg, &x.Source, &x.N); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].TopHit != t {
			out = append(out, RaidHitter{t, []RaidSource{}})
		}
		if x.N > 0 {
			x.Name = names[x.Source]
			h := &out[len(out)-1]
			h.Sources = append(h.Sources, x)
		}
	}
	return out, rows.Err()
}

// sourceNames is every damage source's name for the page.
func sourceNames() map[string]string {
	names := map[string]string{"earlier": "Earlier hits"}
	for _, src := range ledgerSources {
		names[src.key] = src.name
	}
	return names
}

// SourceView is one line of Your boss's damage breakdown.
type SourceView struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	Boss   int64  `json:"boss"`  // on the boss they're on
	Today  int64  `json:"today"` // on all their own bosses today (UTC)
}

// bossSources is where a player's damage on their own boss comes from,
// biggest on this boss first.
func (s *Store) bossSources(user string, now time.Time) ([]SourceView, error) {
	rows, err := s.db.Query(`SELECT source, SUM(boss), SUM(today) FROM (
			SELECT source, n AS boss, 0 AS today FROM boss_dmg WHERE user = ?1 AND ladder = (SELECT ladder FROM users WHERE id = ?1)
			UNION ALL
			SELECT substr(key, 8), 0, n FROM ledger WHERE user = ?1 AND day = ?2 AND key LIKE 'ladder:%'
		) GROUP BY source ORDER BY 2 DESC, 3 DESC, 1`, user, dealDay(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := sourceNames()
	out := []SourceView{}
	for rows.Next() {
		var v SourceView
		if err := rows.Scan(&v.Source, &v.Boss, &v.Today); err != nil {
			return nil, err
		}
		v.Name = names[v.Source]
		out = append(out, v)
	}
	return out, rows.Err()
}

// ledgerHit splits a message's damage by source: Vorpal/Thunderclap slices
// (megaBites of them Mega Vorpal's, thunder Thunderclap's; ladderMega says
// whose ldVorpal is)
// and Rally's extra (raid), echoes, and the rest as a crit or direct hit.
func ledgerHit(q querier, raidIdx int, user string, at time.Time, rd, ld, bites, megaBites, thunder, rally, echoR, echoL, ldVorpal int64, ladderMega, crit, lcrit bool) error {
	kind := func(c bool) string {
		if c {
			return "crit"
		}
		return "direct"
	}
	var kv []any
	if rd > 0 {
		echoR = min(echoR, max(0, rd-bites-rally))
		rest := max(0, rd-bites-rally-echoR)
		kv = append(kv, "raid:vorpal", bites-megaBites-thunder, "raid:megavorpal", megaBites, "raid:thunder", thunder, "raid:rally", rally, "raid:echo", echoR, "raid:"+kind(crit), rest)
		// Rally's extra isn't the hitter's: it went to the ralliers.
		if err := bookRaidDmg(q, raidIdx, user, []sourceDmg{{"vorpal", bites - megaBites - thunder}, {"megavorpal", megaBites}, {"thunder", thunder}, {"echo", echoR}, {kind(crit), rest}}); err != nil {
			return err
		}
	}
	if ld > 0 {
		echoL = min(echoL, max(0, ld-ldVorpal))
		src := "ladder:vorpal"
		if ladderMega {
			src = "ladder:megavorpal"
		}
		kv = append(kv, src, ldVorpal, "ladder:echo", echoL, "ladder:"+kind(lcrit), max(0, ld-ldVorpal-echoL))
	}
	return ledger(q, user, at, kv...)
}

// ledgerSources is the order damage sources are shown in.
var ledgerSources = []struct{ key, name string }{
	{"direct", "Plain hits"}, {"crit", "Crits"}, {"echo", "Echoes"}, {"vorpal", "Vorpal"}, {"megavorpal", "Mega Vorpal"}, {"thunder", "Thunderclap"},
	{"poison", "Poison"}, {"rally", "Rally"}, {"thorns", "Thorns"}, {"voice", "Voice"},
}
