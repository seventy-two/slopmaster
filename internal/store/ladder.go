package store

import (
	"database/sql"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// wallOf is the ladder's wall now: it moves on with every raid kill.
func wallOf(q querier) (int, error) {
	var idx int
	if err := q.QueryRow(`SELECT COALESCE(MAX(idx), 0) FROM raids WHERE ended IS NULL`).Scan(&idx); err != nil {
		return 0, err
	}
	return wallAt(q, idx)
}

// wallAt is the ladder's wall while raid boss idx is up. When the wall's
// pace changed (T7, migration 25), meta "wall_base" kept where it was then
// ("<wall>,<raid idx>"), so it carries on from there and never jumps back.
func wallAt(q querier, idx int) (int, error) {
	v, ok, err := getMeta(q, "wall_base")
	if err != nil || !ok {
		return game.Wall(idx), err
	}
	var base, baseIdx int
	if _, err := fmt.Sscanf(v, "%d,%d", &base, &baseIdx); err != nil {
		return 0, fmt.Errorf("meta wall_base %q: %w", v, err)
	}
	return game.WallFrom(base, baseIdx, idx), nil
}

// dealLadder hits the player's own boss, likewise, and says how many of
// their bosses died.
func dealLadder(tx *sql.Tx, user string, dmg int64, rng *rand.Rand, at time.Time) (int, error) {
	p, err := loadPlayer(tx, user)
	if err != nil {
		return 0, err
	}
	kills := 0
	// Damage already past the boss's HP (after a rebalance lowered it)
	// kills it too and carries on, like the overflow of a big hit.
	for left := dmg; ; {
		boss := p.boss()
		dealt := min(left, max(0, boss.HP-p.ladderDmg))
		p.ladderDmg += dealt
		left -= dealt
		if p.ladderDmg < boss.HP {
			break
		}
		left += p.ladderDmg - boss.HP
		if err := killLadder(tx, p, boss, rng, at); err != nil {
			return kills, err
		}
		kills++
		p.ladder, p.ladderDmg, p.variant = p.ladder+1, 0, game.RollVariant(rng)
		p.traits = rollTraits(rng)
	}
	_, err = tx.Exec(`UPDATE users SET ladder = ?, ladder_variant = ?, ladder_traits = ?, ladder_dmg = ?, dealt = dealt + ? WHERE id = ?`,
		p.ladder, p.variant, p.traits.Encode(), p.ladderDmg, dmg, user)
	return kills, err
}

// forceLadderKills kills a player's next n ladder bosses outright (Vorpal's
// extra kills), loot and all, and returns the HP they had left. Past the
// wall it stops after pastN.
func forceLadderKills(tx *sql.Tx, user string, n, pastN int, rng *rand.Rand, at time.Time) (int64, error) {
	var total int64
	for i := range n {
		p, err := loadPlayer(tx, user)
		if err != nil {
			return 0, err
		}
		if p.pastWall() && i >= pastN {
			break
		}
		left := max(0, p.boss().HP-p.ladderDmg)
		if _, err := dealLadder(tx, user, left, rng, at); err != nil {
			return 0, err
		}
		total += left
	}
	return total, nil
}

// vorpalCarry spends what a dry Vorpal has left over after the boss it killed
// on the player's next ones: bars is in whole bosses' hit points, so 1.5
// kills the next boss and takes half off the one after. Past the wall there
// are never more than pastMax left. It returns the damage done.
func vorpalCarry(tx *sql.Tx, user string, bars, pastMax float64, rng *rand.Rand, at time.Time) (int64, error) {
	var total int64
	for bars > 1e-9 {
		p, err := loadPlayer(tx, user)
		if err != nil {
			return 0, err
		}
		if p.pastWall() {
			bars = min(bars, pastMax)
		}
		hp := p.boss().HP
		left := max(0, hp-p.ladderDmg)
		dmg := min(left, int64(math.Round(bars*float64(hp))))
		if _, err := dealLadder(tx, user, dmg, rng, at); err != nil {
			return 0, err
		}
		total += dmg
		if dmg < left {
			break
		}
		bars -= float64(left) / float64(hp)
	}
	return total, nil
}

// tierOf is the weapon tier a player's drops get: the ladder boss they're on.
func tierOf(q querier, user string) (int, error) {
	var ladder int
	err := q.QueryRow(`SELECT ladder FROM users WHERE id = ?`, user).Scan(&ladder)
	return ladder + 1, err
}

// killLadder moves a player past their ladder boss with its loot. Ladder
// kills are never announced in Discord (15 Dec 2026, the user: with x1.05 a
// boss they come too often); raid kills still are.
func killLadder(tx *sql.Tx, p player, boss game.Boss, rng *rand.Rand, at time.Time) error {
	lo, cursed, err := loadout(tx, p.id)
	if err != nil {
		return err
	}
	if err := jobDone(tx, p.id, game.JobLadderKills, 1, at); err != nil { // a daily job (M6)
		return err
	}
	if lo.Midas {
		if _, err := tx.Exec(`UPDATE users SET slopcoin = slopcoin + ? WHERE id = ?`,
			lo.Grid.CoinsFor(int64(game.MidasCoinsPerBoss*(p.ladder+1))), p.id); err != nil {
			return err
		}
	}
	fx, err := effects(tx, p.id, at)
	if err != nil {
		return err
	}
	// Second Wind is ready again after each of your own kills.
	if _, err := tx.Exec(`UPDATE users SET second_wind = 0 WHERE id = ? AND second_wind != 0`, p.id); err != nil {
		return err
	}
	var drops []Drop
	for _, it := range game.LadderLoot(rng, p.ladder, lo.Trophy, boss, cursed, boolInt(lo.Plunder)+boolInt(fx[game.EffectScavenge] > 0)+boolInt(lo.Grid.Has(game.DeepPockets))) {
		if _, err := addItem(tx, p.id, it, boss.Name, at); err != nil {
			return err
		}
		drops = append(drops, dropOf(p.name, it))
	}
	return addKill(tx, kill{"ladder", p.ladder, boss.Name, p.id, []TopHit{{p.name, boss.HP}}, drops, false, -1, "", "", nil, "", 1}, at)
}

// CatchUpLadders kills, at once, every ladder boss a player has already
// done more damage to than it has HP (after a rebalance lowers ladder HP),
// rather than waiting for their next message. It returns how many players
// moved.
func (s *Store) CatchUpLadders(now time.Time) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n, err := catchUp(tx, now)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// catchUp is CatchUpLadders inside a transaction.
func catchUp(tx *sql.Tx, now time.Time) (int, error) {
	wall, err := wallOf(tx)
	if err != nil {
		return 0, err
	}
	rows, err := tx.Query(`SELECT id, ladder, ladder_variant, ladder_dmg FROM users WHERE ladder_dmg > 0`)
	if err != nil {
		return 0, err
	}
	var due []string
	for rows.Next() {
		var id string
		var n int
		var v game.Variant
		var dmg int64
		if err := rows.Scan(&id, &n, &v, &dmg); err != nil {
			rows.Close()
			return 0, err
		}
		if dmg >= game.Ladder(n, wall).With(v).HP {
			due = append(due, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range due {
		h := fnv.New64a()
		h.Write([]byte(id))
		rng := rand.New(rand.NewPCG(uint64(now.Unix()), h.Sum64()))
		if _, err := dealLadder(tx, id, 0, rng, now); err != nil {
			return 0, err
		}
	}
	return len(due), nil
}
