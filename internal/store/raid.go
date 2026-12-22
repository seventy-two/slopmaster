package store

import (
	"database/sql"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// dealRaid hits the raid boss. Damage past a kill is lost (the Season 2
// review, T6: it used to carry on to the next boss, so one message or
// poison tick could kill several), and a new boss takes no damage until
// it arrives (raidArrival after the kill).
func dealRaid(tx *sql.Tx, user string, dmg int64, rng *rand.Rand, at time.Time) error {
	_, err := dealRaidAs(tx, user, dmg, true, rng, at)
	return err
}

// dealRaidAs is dealRaid; with attacks false, crossing a tenth sets off no
// attack. Thorns damage uses it (17 Dec 2026): it's itself a reply to an
// attack, and four Thorns each setting off the next attack knocked a raid
// boss from 90% to 30% in one second, its owner out and 8 bosses up their
// ladder past the wall. It returns the damage that landed.
func dealRaidAs(tx *sql.Tx, user string, dmg int64, attacks bool, rng *rand.Rand, at time.Time) (int64, error) {
	return dealRaidSplit(tx, []credit{{id: user, dmg: dmg}}, attacks, rng, at)
}

// credit is a share of a raid hit and whose name it goes under. slice is
// how much of it is Vorpal, Mega Vorpal or Thunderclap taking a fixed share
// of the boss (R3): luck, which shouldn't make the next boss bigger.
type credit struct {
	id    string
	dmg   int64
	slice int64
	// fill is how much of the rest (0 to 1) is the minimum hit topping a gun
	// up (R5). It grows with the boss, so it doesn't size the next one either.
	fill float64
}

// dealRaidSplit is one hit on the raid boss booked to several players (Rally,
// M1): parts[0] is the hitter, who lands any killing blow. A hit bigger than
// the HP left is cut down evenly, the hitter taking what rounding leaves.
// It returns the damage that landed: none before the boss arrives, nothing
// past its last hit point and nothing past Overheat (R4).
func dealRaidSplit(tx *sql.Tx, parts []credit, attacks bool, rng *rand.Rand, at time.Time) (int64, error) {
	h, err := dealRaidHit(tx, parts, attacks, rng, at)
	return h.landed, err
}

// raidHit is what a hit on the raid boss did: the damage that landed, and
// how much Overheat held back (R4).
type raidHit struct {
	landed, overheat int64
}

// overheatOn says whether Overheat holds raid damage back (R4). A seam: most
// tests predate it; TestOverheat turns it on.
var overheatOn = true

// dealRaidHit is dealRaidSplit, saying how much Overheat held back too.
func dealRaidHit(tx *sql.Tx, parts []credit, attacks bool, rng *rand.Rand, at time.Time) (raidHit, error) {
	var res raidHit
	var total int64
	for _, c := range parts {
		total += c.dmg
	}
	if total <= 0 {
		return res, nil
	}
	raidIdx, raidDmg, boss, err := raidAt(tx, at)
	if err != nil {
		return res, err
	}
	if ok, err := raidArrived(tx, raidIdx, at); err != nil || !ok {
		return res, err
	}
	// Overheat (R4): each player's raid damage is capped at a share of the
	// boss's full hit points in any OverheatSecs; past that their gun has
	// overheated on the raid (their own boss still takes it all). Slices
	// cut through. A worn-out boss has nothing left to hold back.
	if overheatOn && raidDmg < boss.HP {
		_, _, full, err := currentRaid(tx)
		if err != nil {
			return res, err
		}
		limit := game.OverheatCap(full.HP)
		total = 0
		for i := range parts {
			held, err := overheat(tx, raidIdx, &parts[i], limit, at)
			if err != nil {
				return res, err
			}
			res.overheat += held
			total += parts[i].dmg
		}
		if total <= 0 {
			return res, nil
		}
	}
	// A tired boss may already have less HP than the damage on it: the next
	// hit kills it (it counts as 1 damage, so the finisher has a share).
	dealt := min(total, max(1, boss.HP-raidDmg))
	if dealt < total {
		left := dealt
		for i := len(parts) - 1; i > 0; i-- {
			parts[i].dmg = int64(float64(parts[i].dmg) * float64(dealt) / float64(total))
			left -= parts[i].dmg
		}
		parts[0].dmg = left
	}
	var uncounted int64 // what the next boss isn't sized on
	for _, c := range parts {
		slice := min(c.slice, c.dmg)
		uncounted += slice + int64(float64(c.dmg-slice)*c.fill)
	}
	if uncounted > 0 {
		if _, err := tx.Exec(`UPDATE raids SET slices = slices + ? WHERE idx = ?`, uncounted, raidIdx); err != nil {
			return res, err
		}
	}
	for _, c := range parts {
		if c.dmg <= 0 {
			continue
		}
		if _, err := tx.Exec(`UPDATE users SET raid_dealt = raid_dealt + ? WHERE id = ?`, c.dmg, c.id); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`INSERT INTO raid_dmg (raid, user, dmg) VALUES (?, ?, ?)
			ON CONFLICT(raid, user) DO UPDATE SET dmg = dmg + excluded.dmg`, raidIdx, c.id, c.dmg); err != nil {
			return res, err
		}
	}
	// First Blood (M2): the first hit on this boss by a person.
	if _, err := tx.Exec(`UPDATE raids SET first_blood = ? WHERE idx = ? AND first_blood = ''
		AND NOT (SELECT bot FROM users WHERE id = ?)`, parts[0].id, raidIdx, parts[0].id); err != nil {
		return res, err
	}
	from := game.Step(boss.HP, raidDmg)
	raidDmg += dealt
	if raidDmg >= boss.HP {
		res.landed = dealt
		_, err := killRaid(tx, raidIdx, boss, parts[0].id, rng, at)
		return res, err
	}
	if _, err := tx.Exec(`UPDATE raids SET dmg = ? WHERE idx = ?`, raidDmg, raidIdx); err != nil {
		return res, err
	}
	// Each tenth of its HP gone, it hits back: once a hit, at the deepest
	// threshold crossed (Season 2, S3; a Mega Vorpal used to set off five
	// sweeps at once).
	res.landed = dealt
	if to := game.Step(boss.HP, raidDmg); attacks && to > from {
		return res, bossAttack(tx, raidIdx, boss, to, rng, at)
	}
	return res, nil
}

// overheat cuts a player's part of a raid hit to what Overheat lets through
// (R4) and says how much it held back. Their heat (raid_dmg.heat) counts
// the damage that got through since the window opened (heat_at): a window
// opens with the first hit after the last one closed.
func overheat(tx *sql.Tx, raidIdx int, c *credit, limit int64, at time.Time) (int64, error) {
	plain := c.dmg - min(c.slice, c.dmg)
	if plain <= 0 {
		return 0, nil
	}
	var heat, heatAt int64
	err := tx.QueryRow(`SELECT heat, heat_at FROM raid_dmg WHERE raid = ? AND user = ?`, raidIdx, c.id).Scan(&heat, &heatAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if at.Unix()-heatAt >= game.OverheatSecs {
		heat, heatAt = 0, at.Unix()
	}
	through := min(plain, max(0, limit-heat))
	if _, err := tx.Exec(`INSERT INTO raid_dmg (raid, user, dmg, heat, heat_at) VALUES (?, ?, 0, ?, ?)
		ON CONFLICT(raid, user) DO UPDATE SET heat = excluded.heat, heat_at = excluded.heat_at`, raidIdx, c.id, heat+through, heatAt); err != nil {
		return 0, err
	}
	c.dmg -= plain - through
	return plain - through, nil
}

// raidArrived says whether raid boss idx has arrived at a moment: a new one
// comes raidArrival seconds after the last died (its started time).
func raidArrived(q querier, idx int, at time.Time) (bool, error) {
	var started int64
	err := q.QueryRow(`SELECT started FROM raids WHERE idx = ?`, idx).Scan(&started)
	return at.Unix() >= started, err
}

// raidAge is how old raid boss idx is at a moment, in seconds of chat time
// (R1; the wall clock with chatTime off). It's what tiring and sizing go by.
func raidAge(q querier, idx int, at time.Time) (int64, error) {
	var started, clockStart int64
	if err := q.QueryRow(`SELECT started, COALESCE(clock_start, started) FROM raids WHERE idx = ?`, idx).Scan(&started, &clockStart); err != nil {
		return 0, err
	}
	if !chatTime {
		return at.Unix() - started, nil
	}
	clock, _, err := chatClock(q, at)
	return clock - clockStart, err
}

// raidArrival is how long after a raid kill the next boss arrives (a seam:
// most tests have it arrive at once).
var raidArrival = func() int64 { return game.RaidArrivalSecs }

// raidAt is the raid boss at a moment: its number, the damage on it, and
// the boss as it is then (tired, if it's old enough).
func raidAt(q querier, at time.Time) (int, int64, game.Boss, error) {
	idx, dmg, b, err := currentRaid(q)
	if err != nil {
		return idx, dmg, b, err
	}
	age, err := raidAge(q, idx, at)
	if err != nil {
		return idx, dmg, b, err
	}
	return idx, dmg, b.Tired(age), nil
}

// rallier is someone raising a player's Rally.
type rallier struct{ id, name string }

// rallying is who counts towards a player's Rally on raid idx ("" for
// everyone in it; Season 2, S6): each other person (not a bot) who has
// hurt the boss, isn't knocked out and has chatted in the last
// game.RallyWindow. game.Rally turns them into the bonus.
func rallying(q querier, idx int, user string, at time.Time) ([]rallier, error) {
	rows, err := q.Query(`SELECT u.id, u.name, u.out, u.hp_at FROM raid_dmg r JOIN users u ON u.id = r.user
		WHERE r.raid = ? AND r.dmg > 0 AND r.user != ? AND u.bot = 0 AND u.last_msg_at >= ? ORDER BY r.dmg DESC, u.name`,
		idx, user, at.Unix()-game.RallyWindow)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rallier
	for rows.Next() {
		var r rallier
		var ko bool
		var koAt int64
		if err := rows.Scan(&r.id, &r.name, &ko, &koAt); err != nil {
			return nil, err
		}
		if !game.StillOut(ko, koAt, at.Unix()) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// currentRaid is the raid boss now: its number, the damage on it, and the
// boss as it spawned (raidAt has it as it is now).
func currentRaid(q querier) (int, int64, game.Boss, error) {
	var idx int
	var dmg int64
	var v game.Variant
	var power float64
	var traits string
	var mut game.Mutator
	err := q.QueryRow(`SELECT idx, dmg, variant, power, traits, mutator FROM raids WHERE ended IS NULL ORDER BY idx DESC LIMIT 1`).Scan(&idx, &dmg, &v, &power, &traits, &mut)
	b := game.Raid(idx).With(v).Scaled(power).Mutated(mut)
	b.Traits = game.ParseTraits(traits)
	return idx, dmg, b, err
}
