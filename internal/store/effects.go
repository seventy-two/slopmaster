package store

import (
	"fmt"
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
// running, up to a limit from now (game.Grid.ArtefactSecs) (16 Dec 2026, review 3: it
// used to restart).
func startEffect(q querier, user string, e game.Effect, at time.Time) error {
	now := at.Unix()
	g, err := gridOf(q, user)
	if err != nil {
		return err
	}
	each, most := g.ArtefactSecs()
	_, err = q.Exec(`INSERT INTO effects (user, kind, until) VALUES (?, ?, ?)
		ON CONFLICT (user, kind) DO UPDATE SET until = MIN(MAX(until, ?) + ?, ?)`,
		user, e, now+each, now, each, now+most)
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

// Deactivate ends one of a player's running artefacts early (20 Dec 2026,
// the user: holds over a plainer gun's bar locked people to their weapon).
// effect is an artefact effect, or game.EffectDamage for the damage boost.
// What it held of the bar is free at once; nothing is refunded. Once nothing
// else runs, an Hourglass's hold goes too.
func (s *Store) Deactivate(user string, effect game.Effect, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var name string
	if effect == game.EffectDamage {
		p, err := loadPlayer(tx, user)
		if err != nil {
			return "", err
		}
		if p.boostAt(now) <= 1 {
			return "", refuse("You have no damage artefact running.")
		}
		if _, err := tx.Exec(`UPDATE users SET boost = 1, boost_until = 0 WHERE id = ?`, user); err != nil {
			return "", err
		}
		name = fmt.Sprintf("%d× damage", p.boost)
	} else {
		res, err := tx.Exec(`DELETE FROM effects WHERE user = ? AND kind = ? AND until > ?`, user, effect, now.Unix())
		if err != nil {
			return "", err
		}
		if n, _ := res.RowsAffected(); n == 0 || effect == game.EffectHourglass {
			return "", refuse("That artefact isn't running.")
		}
		name = effectNames[effect]
	}
	if _, err := tx.Exec(`DELETE FROM reserves WHERE user = ? AND kind = ?`, user, effect); err != nil {
		return "", err
	}
	var others int
	if err := tx.QueryRow(`SELECT (SELECT COUNT(*) FROM effects WHERE user = ? AND until > ?) +
		(SELECT COUNT(*) FROM users WHERE id = ? AND boost > 1 AND boost_until > ?)`, user, now.Unix(), user, now.Unix()).Scan(&others); err != nil {
		return "", err
	}
	if others == 0 {
		if _, err := tx.Exec(`DELETE FROM reserves WHERE user = ?`, user); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Stopped %s. Its adrenaline is free again.", name), nil
}
