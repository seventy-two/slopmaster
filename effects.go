package main

import (
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// Artefact effects (14 Dec 2026): Lucky Charm, Shield, Booster, Venom,
// Vorpal Edge, Midas Charm and Echo. A player has at most one of each kind
// running; damage artefacts are users.boost instead.

// effects is the effects a player has running at a time, with when each ends.
func effects(q querier, user string, at time.Time) (map[game.Effect]int64, error) {
	rows, err := q.Query(`SELECT kind, until FROM effects WHERE user = ? AND until > ?`, user, at.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[game.Effect]int64{}
	for rows.Next() {
		var k game.Effect
		var until int64
		if err := rows.Scan(&k, &until); err != nil {
			return nil, err
		}
		out[k] = until
	}
	return out, rows.Err()
}

// startEffect starts an effect for a player, or adds its time to one still
// running, up to game.EffectMaxSeconds from now (16 Dec 2026, review 3: it
// used to restart).
func startEffect(q querier, user string, e game.Effect, at time.Time) error {
	now := at.Unix()
	_, err := q.Exec(`INSERT INTO effects (user, kind, until) VALUES (?, ?, ?)
		ON CONFLICT (user, kind) DO UPDATE SET until = MIN(MAX(until, ?) + ?, ?)`,
		user, e, now+game.EffectSeconds(e), now, game.EffectSeconds(e), now+game.EffectMaxSeconds)
	return err
}

// useShield spends a player's Shield if they have one up, saying whether
// it blocked.
func useShield(q querier, user string, at time.Time) (bool, error) {
	// A Shield blocks every attack and rage while it lasts (one attack, until
	// 15 Dec 2026: the user).
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM effects WHERE user = ? AND kind = ? AND until > ?`, user, game.EffectShield, at.Unix()).Scan(&n)
	return n > 0, err
}

// Adrenaline (18 Dec 2026, the user): it no longer fills from chat. The bar
// is game.AdrenalineCap, and every running artefact holds its cost of it
// until it ends; what's left is free to spend.

// reserved is how much of a player's adrenaline running artefacts hold.
func reserved(q querier, user string, at time.Time) (float64, error) {
	var n float64
	err := q.QueryRow(`SELECT COALESCE(SUM(cost), 0) FROM reserves WHERE user = ? AND until > ?`, user, at.Unix()).Scan(&n)
	return n, err
}

// freeAdrenaline is the adrenaline a player can spend now: the cap less what
// running artefacts hold, never below 0.
func freeAdrenaline(q querier, user string, limit float64, at time.Time) (float64, error) {
	r, err := reserved(q, user, at)
	return max(0, limit-r), err
}

// reserve holds cost of a player's adrenaline until a time.
func reserve(q querier, user, kind string, cost int, until int64) error {
	_, err := q.Exec(`INSERT INTO reserves (user, kind, cost, until) VALUES (?, ?, ?, ?)`, user, kind, cost, until)
	return err
}
