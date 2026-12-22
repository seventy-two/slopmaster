package store

import (
	"math"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// vitals is a player's level and hit points at a moment.
type vitals struct {
	level, max int
	base       int     // max without the Slop Grid's: what healing goes by
	perSec     float64 // hit points healed a second
	grid       game.Grid
	hp         float64
	out        bool  // knocked out of the current raid
	backIn     int64 // seconds until a knockout wears off
}

func loadVitals(q querier, user string, now time.Time) (vitals, error) {
	var xp, hpAt, boostTo int64
	var hp float64
	var out bool
	err := q.QueryRow(`SELECT xp, hp, hp_at, out, COALESCE((SELECT until FROM effects WHERE user = users.id AND kind = ?), 0) FROM users WHERE id = ?`,
		game.EffectRegen, user).Scan(&xp, &hp, &hpAt, &out, &boostTo)
	if err != nil {
		return vitals{}, err
	}
	g, err := gridOf(q, user)
	if err != nil {
		return vitals{}, err
	}
	return vitalsOf(xp, hp, hpAt, out, boostTo, g, now), nil
}

// vitalsOf works out a player's vitals; boostTo is when their Booster ends
// (0: none). Starting one sets their HP, so all the time since hpAt until
// then was boosted.
func vitalsOf(xp int64, hp float64, hpAt int64, out bool, boostTo int64, g game.Grid, now time.Time) vitals {
	v := vitals{level: game.Level(xp), out: game.StillOut(out, hpAt, now.Unix())}
	v.grid, v.base = g, game.MaxHP(v.level)
	v.max = v.base + int(g.HP)
	v.perSec = float64(v.base) / game.RegenSeconds * (1 + g.Regen/100)
	v.hp = game.HPNowAt(hp, hpAt, now.Unix(), v.max, v.perSec, out, 0, boostTo)
	if v.out {
		v.backIn = hpAt + game.KnockoutSeconds - now.Unix()
	}
	return v
}

// setHP stores a player's hit points as of now (regeneration counts on
// from there). At 0 they're knocked out.
func setHP(q querier, user string, hp float64, now time.Time) error {
	out := hp <= 0
	at := now.Unix()
	if out {
		// Light Sleeper: knocked out an hour ago, as far as coming back goes.
		if g, err := gridOf(q, user); err != nil {
			return err
		} else if g.Has(game.LightSleeper) {
			at -= game.LightSleeperSecs
		}
	}
	if _, err := q.Exec(`UPDATE users SET hp = ?, hp_at = ?, out = ? WHERE id = ?`, math.Max(0, hp), at, boolInt(out), user); err != nil {
		return err
	}
	if !out {
		return nil
	}
	// Knocked out: every artefact running stops (15 Dec 2026, the user).
	if _, err := q.Exec(`DELETE FROM effects WHERE user = ?`, user); err != nil {
		return err
	}
	// ...and lets go of the adrenaline they held.
	if _, err := q.Exec(`DELETE FROM reserves WHERE user = ?`, user); err != nil {
		return err
	}
	_, err := q.Exec(`UPDATE users SET boost = 1, boost_until = 0, medic = 0 WHERE id = ?`, user)
	return err
}

// heal adds hit points to a player who isn't knocked out.
func heal(q querier, user string, amount float64, now time.Time) error {
	if amount <= 0 {
		return nil
	}
	v, err := loadVitals(q, user, now)
	if err != nil || v.out || v.hp >= float64(v.max) {
		return err
	}
	return setHP(q, user, math.Min(float64(v.max), v.hp+amount), now)
}
