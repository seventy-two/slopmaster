package store

import "time"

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
