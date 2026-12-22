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
//	raid:<source>, ladder:<source>  damage: direct, crit, echo, vorpal
//	                          (Vorpal and Thunderclap's slices), megavorpal
//	                          (in vorpal until 22 Dec 2026), rally (raid),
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
	var on, booked, total int64
	if err := q.QueryRow(`SELECT ladder, ladder_dmg FROM users WHERE id = ?`, user).Scan(&ladder, &on); err != nil {
		return err
	}
	if _, err := q.Exec(`DELETE FROM boss_dmg WHERE user = ? AND ladder != ?`, user, ladder); err != nil {
		return err
	}
	if err := q.QueryRow(`SELECT COALESCE(SUM(n), 0) FROM boss_dmg WHERE user = ? AND ladder = ?`, user, ladder).Scan(&booked); err != nil {
		return err
	}
	for _, s := range by {
		total += s.n
	}
	left := on - booked
	if left <= 0 || total <= 0 {
		return nil
	}
	fresh := left
	for i, s := range by {
		n := int64(float64(fresh) * (float64(s.n) / float64(total)))
		if n = min(n, left); i == len(by)-1 {
			n = left // the rounding goes on the last
		}
		left -= n
		if n == 0 {
			continue
		}
		if _, err := q.Exec(`INSERT INTO boss_dmg (user, ladder, source, n) VALUES (?, ?, ?, ?)
			ON CONFLICT (user, ladder, source) DO UPDATE SET n = n + excluded.n`, user, ladder, s.source, n); err != nil {
			return err
		}
	}
	return nil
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
	names := map[string]string{"earlier": "Before this was counted"}
	for _, src := range ledgerSources {
		names[src.key] = src.name
	}
	names["vorpal"] = "Vorpal" // Thunderclap is for the raid boss only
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
// (megaBites of them Mega Vorpal's; ladderMega says whose ldVorpal is)
// and Rally's extra (raid), echoes, and the rest as a crit or direct hit.
func ledgerHit(q querier, user string, at time.Time, rd, ld, bites, megaBites, rally, echoR, echoL, ldVorpal int64, ladderMega, crit, lcrit bool) error {
	kind := func(c bool) string {
		if c {
			return "crit"
		}
		return "direct"
	}
	var kv []any
	if rd > 0 {
		echoR = min(echoR, max(0, rd-bites-rally))
		kv = append(kv, "raid:vorpal", bites-megaBites, "raid:megavorpal", megaBites, "raid:rally", rally, "raid:echo", echoR, "raid:"+kind(crit), max(0, rd-bites-rally-echoR))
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
	{"direct", "Plain hits"}, {"crit", "Crits"}, {"echo", "Echoes"}, {"vorpal", "Vorpal and Thunderclap"}, {"megavorpal", "Mega Vorpal"},
	{"poison", "Poison"}, {"rally", "Rally"}, {"thorns", "Thorns"}, {"voice", "Voice"},
}
