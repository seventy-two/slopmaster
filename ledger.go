package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// The season ledger (the Season 2 review, M7, the user's yes): running
// totals for each player and day (UTC), so a review can say how much damage
// Vorpal did over a season or what people buy. The hits table keeps only
// the newest 200. Keys:
//
//	msgs                      counted messages
//	raid:<source>, ladder:<source>  damage: direct, crit, echo, vorpal
//	                          (Vorpal and Thunderclap's slices), rally (raid),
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
	}
	return nil
}

// ledgerHit splits a message's damage by source: Vorpal/Thunderclap slices
// and Rally's extra (raid), echoes, and the rest as a crit or direct hit.
func ledgerHit(q querier, user string, at time.Time, rd, ld, bites, rally, echoR, echoL, ldVorpal int64, crit, lcrit bool) error {
	kind := func(c bool) string {
		if c {
			return "crit"
		}
		return "direct"
	}
	var kv []any
	if rd > 0 {
		echoR = min(echoR, max(0, rd-bites-rally))
		kv = append(kv, "raid:vorpal", bites, "raid:rally", rally, "raid:echo", echoR, "raid:"+kind(crit), max(0, rd-bites-rally-echoR))
	}
	if ld > 0 {
		echoL = min(echoL, max(0, ld-ldVorpal))
		kv = append(kv, "ladder:vorpal", ldVorpal, "ladder:echo", echoL, "ladder:"+kind(lcrit), max(0, ld-ldVorpal-echoL))
	}
	return ledger(q, user, at, kv...)
}

// ledgerSources is the order damage sources are shown in.
var ledgerSources = []struct{ key, name string }{
	{"direct", "Plain hits"}, {"crit", "Crits"}, {"echo", "Echoes"}, {"vorpal", "Vorpal and Thunderclap"},
	{"poison", "Poison"}, {"rally", "Rally"}, {"thorns", "Thorns"}, {"voice", "Voice"},
}

// LedgerHelp is the season ledger as Help blocks: the server's damage by
// source, then messages, artefacts, slopcoin and the most bought things.
func (s *Store) LedgerHelp() ([]HelpBlock, error) {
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
	var raidAll, ladderAll int64
	for _, src := range ledgerSources {
		raidAll += sum["raid:"+src.key]
		ladderAll += sum["ladder:"+src.key]
	}
	share := func(n, all int64) string {
		if all == 0 || n == 0 {
			return "–"
		}
		return fmt.Sprintf("%s (%s)", short(n), pct(float64(n)/float64(all)))
	}
	var dmg [][]string
	for _, src := range ledgerSources {
		r, l := sum["raid:"+src.key], sum["ladder:"+src.key]
		if r == 0 && l == 0 {
			continue
		}
		dmg = append(dmg, []string{src.name, share(r, raidAll), share(l, ladderAll)})
	}
	var buys []struct {
		name string
		n    int64
	}
	for k, n := range sum {
		if t, ok := strings.CutPrefix(k, "buy:"); ok {
			buys = append(buys, struct {
				name string
				n    int64
			}{game.Things[t].Name, n})
		}
	}
	slices.SortFunc(buys, func(a, b struct {
		name string
		n    int64
	}) int {
		return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.name, b.name))
	})
	var bought []string
	for i, b := range buys {
		if i == 5 {
			break
		}
		bought = append(bought, fmt.Sprintf("%s ×%s", b.name, commas(b.n)))
	}
	blocks := []HelpBlock{
		p("The ledger: this season's damage by where it came from, since the ledger started (raid damage counts what each message did, even past the boss's last hit point)."),
		table([]string{"Source", "Raid damage", "Your own bosses"}, dmg),
		p("Messages counted: %s. Artefacts used: %s. Slopcoin earned: %s; spent: %s. Power-ups made in the Forge: %s.",
			commas(sum["msgs"]), commas(sum["artefacts"]), commas(sum["coins:earned"]), commas(sum["coins:spent"]), commas(sum["forge"])),
	}
	if len(bought) > 0 {
		blocks = append(blocks, p("Most bought in the shop: %s.", strings.Join(bought, ", ")))
	}
	return blocks, nil
}

// short writes a big number briefly: 1,234 / 45.6k / 7.89M / 1.2e+18.
func short(n int64) string {
	f := float64(n)
	for _, u := range []struct {
		at, unit float64
		sfx      string
	}{{1e15, 1e15, "Q"}, {1e12, 1e12, "T"}, {1e9, 1e9, "B"}, {1e6, 1e6, "M"}, {1e4, 1e3, "k"}} {
		if f >= u.at {
			return fmt.Sprintf("%.3g%s", f/u.unit, u.sfx)
		}
	}
	return commas(n)
}
