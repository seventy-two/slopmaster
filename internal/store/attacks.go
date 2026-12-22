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

// target is a player a raid boss can hit: alive, and has hurt it.
type target struct {
	id, name string
	dmg      int64
	quiet    bool // not named in Discord (isQuiet)
}

func targets(tx *sql.Tx, raid int, now time.Time) ([]target, error) {
	rows, err := tx.Query(`SELECT r.user, u.name, r.dmg, u.out, u.hp_at, u.bot OR NOT u.joined FROM raid_dmg r JOIN users u ON u.id = r.user
		WHERE r.raid = ? AND r.dmg > 0 ORDER BY r.dmg DESC, r.user`, raid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []target
	for rows.Next() {
		var t target
		var ko bool
		var koAt int64
		if err := rows.Scan(&t.id, &t.name, &t.dmg, &ko, &koAt, &t.quiet); err != nil {
			return nil, err
		}
		if !game.StillOut(ko, koAt, now.Unix()) {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

// bossAttack is raid boss idx hitting back at threshold step (as it drops
// to game.StepPct(step) % HP): usually at everyone who has hurt it, for hit
// points set by its level (game.AttackHP), but a variant boss sometimes flies into a rage
// at one of them instead.
func bossAttack(tx *sql.Tx, idx int, boss game.Boss, step int, rng *rand.Rand, at time.Time) error {
	pct := game.StepPct(step)
	ts, err := targets(tx, idx, at)
	if err != nil || len(ts) == 0 {
		return err
	}
	// Taunt: while anyone has one running, attacks and rages land on them
	// alone, and attacks take half as much (Season 3, R12: taking nine
	// attacks alone just knocked you out). A rage still knocks out.
	var taunters []target
	for _, t := range ts {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM effects WHERE user = ? AND kind = ? AND until > ?`, t.id, game.EffectTaunt, at.Unix()).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			taunters = append(taunters, t)
		}
	}
	share := game.MutatedSweep(game.SweepShare(step, boss.Variant, sweepKills(idx)), boss.Mutator)
	level, err := raidLevel(tx, idx)
	if err != nil {
		return err
	}
	if len(taunters) > 0 {
		ts = taunters
		share *= game.TauntShare
	}
	if boss.CanRage() && rng.Float64() < game.RageChance {
		t := pickByDamage(rng, ts)
		if blocked, err := useShield(tx, t.id, at); err != nil || blocked {
			if err != nil {
				return err
			}
			return addEventShort(tx, "rage", fmt.Sprintf("💢 %s flies into a rage and goes for %s, but their Shield takes it.", boss.Name, t.name),
				fmt.Sprintf("💢 Rage at %s, blocked by a Shield", t.name), !t.quiet, at, t.id)
		}
		v, err := loadVitals(tx, t.id, at)
		if err != nil {
			return err
		}
		if err := raidStat(tx, idx, t.id, `sweeps = sweeps + 1`); err != nil { // Punching Bag (M2)
			return err
		}
		// A rage always knocks its target out (15 Dec 2026, the user: it
		// makes the Shield worth having). It used to be 4x a normal attack.
		// Unbroken: the first one from each raid boss, before a Second Wind.
		if held, err := unbroken(tx, idx, t.id, v.grid, at); err != nil || held {
			if err != nil {
				return err
			}
			return addEventShort(tx, "rage", fmt.Sprintf("💢 %s flies into a rage and goes for %s, who won't go down.", boss.Name, t.name),
				fmt.Sprintf("💢 Rage at %s, who won't go down (Unbroken)", t.name), !t.quiet, at, t.id)
		}
		if held, err := secondWind(tx, t.id, at); err != nil || held {
			if err != nil {
				return err
			}
			return addEventShort(tx, "rage", fmt.Sprintf("💢 %s flies into a rage and goes for %s, who holds on with a Second Wind.", boss.Name, t.name),
				fmt.Sprintf("💢 Rage at %s, held on (Second Wind)", t.name), !t.quiet, at, t.id)
		}
		if err := setHP(tx, t.id, 0, at); err != nil {
			return err
		}
		text := fmt.Sprintf("💢 %s flies into a rage and goes for %s: %d damage. %s is out of the raid.%s", boss.Name, t.name, int(math.Ceil(v.hp)), t.name, taunt(boss, idx, step))
		return addEventShort(tx, "rage", text, fmt.Sprintf("💢 Rage: %s knocked out", t.name), !t.quiet, at, t.id)
	}

	var downed, loudDowned, shielded, hit, held []string
	var attacked, downedIDs []string // for their timelines
	for _, t := range ts {
		attacked = append(attacked, t.id)
		blocked, err := useShield(tx, t.id, at)
		if err == nil && !blocked {
			blocked, err = useMedic(tx, t.id)
		}
		if err != nil {
			return err
		} else if blocked {
			shielded = append(shielded, t.name)
			// Thorns still hit back when a Shield takes the sweep (16 Dec 2026, the user).
			if err := thorns(tx, t.id, idx, at, boss.Mutator); err != nil {
				return err
			}
			continue
		}
		hit = append(hit, t.name)
		if err := raidStat(tx, idx, t.id, `sweeps = sweeps + 1`); err != nil { // Punching Bag (M2)
			return err
		}
		v, err := loadVitals(tx, t.id, at)
		if err != nil {
			return err
		}
		dmg := game.AttackHP(share, level, v.level) * (1 - v.grid.Guard/100)
		if err := thorns(tx, t.id, idx, at, boss.Mutator); err != nil {
			return err
		}
		if v.hp-dmg <= 0 {
			if ok, err := secondWind(tx, t.id, at); err != nil {
				return err
			} else if ok {
				held = append(held, t.name)
				continue
			}
		}
		if err := setHP(tx, t.id, v.hp-dmg, at); err != nil {
			return err
		}
		if v.hp-dmg <= 0 {
			downed = append(downed, t.name)
			downedIDs = append(downedIDs, t.id)
			if !t.quiet {
				loudDowned = append(loudDowned, t.name)
			}
		}
	}
	who := fmt.Sprintf("%d players", len(hit))
	if len(hit) == 1 {
		who = hit[0]
	}
	text := fmt.Sprintf("%s hits back at %d%%: %s.%s", boss.Name, pct, attackText(share, level, who), taunt(boss, idx, step))
	short := fmt.Sprintf("%d%%: %s HP off %s", pct, attackSize(share, level), who)
	if len(shielded) > 0 {
		text += fmt.Sprintf(" %s blocked it with a Shield.", andList(shielded))
		short += fmt.Sprintf(" (%s blocked)", andList(shielded))
		if len(hit) == 0 {
			text = fmt.Sprintf("%s hits back at %d%%, but %s blocked it with a Shield.", boss.Name, pct, andList(shielded))
			short = fmt.Sprintf("%d%%: %s blocked it", pct, andList(shielded))
		}
	}
	if len(held) > 0 {
		short += fmt.Sprintf(" (%s held on)", andList(held))
		text += fmt.Sprintf(" %s held on with a Second Wind.", andList(held))
	}
	if err := addEventShort(tx, "attack", text, short, false, at, attacked...); err != nil {
		return err
	}
	if len(downed) == 0 {
		return nil
	}
	// Discord hears only about people (no bots, nobody on autopilot); the
	// page's feed lists everyone.
	// Her own knockout verbs (Season 3, U6), else the generic ones; the
	// same one roll as before either way.
	verb := rng.IntN(len(knockVerbs))
	named := loudDowned
	if len(named) == 0 { // not posted, so the page's own copy names them
		named = downed
	}
	return addEventShort(tx, "knockout", fmt.Sprintf("☠️ %s %s.%s", boss.Name, boss.Look.KnockLine(verb, knockVerbs, andList(named)), taunt(boss, idx, step)),
		fmt.Sprintf("☠️ %s knocked out", andList(downed)), false && len(loudDowned) > 0, at, downedIDs...) // not posted for now (18 Dec 2026, the user)
}

// raidLevel is the level raid boss idx fights at (0: each player's own).
func raidLevel(q querier, idx int) (level int, err error) {
	err = q.QueryRow(`SELECT level FROM raids WHERE idx = ?`, idx).Scan(&level)
	return level, err
}

// attackSize is what an attack takes, for the feed: hit points ("280"), or a
// share ("33%") from a boss with no level.
func attackSize(share float64, level int) string {
	if level <= 0 {
		return fmt.Sprintf("%d%%", int(math.Round(share*100)))
	}
	return fmt.Sprint(int(math.Round(game.AttackHP(share, level, level))))
}

// attackText is an attack in words.
func attackText(share float64, level int, who string) string {
	if level <= 0 {
		return fmt.Sprintf("%s of the HP of %s", attackSize(share, level), who)
	}
	return fmt.Sprintf("%s damage to %s", attackSize(share, level), who)
}

// unbroken spends a player's Unbroken on raid boss idx, if they have it and
// haven't yet, leaving them on game.SecondWindHP; it says whether it did.
func unbroken(tx *sql.Tx, idx int, user string, g game.Grid, at time.Time) (bool, error) {
	if !g.Has(game.Unbroken) {
		return false, nil
	}
	res, err := tx.Exec(`UPDATE raid_dmg SET unbroken = 1 WHERE raid = ? AND user = ? AND unbroken = 0`, idx, user)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	return true, setHP(tx, user, game.SecondWindHP, at)
}

// useMedic spends the block a Medkit left (Field Medic), if there is one.
func useMedic(tx *sql.Tx, user string) (bool, error) {
	res, err := tx.Exec(`UPDATE users SET medic = 0 WHERE id = ? AND medic = 1`, user)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// secondWind spends a player's Second Wind, if they have one ready, leaving
// them on game.SecondWindHP; it says whether it did.
func secondWind(tx *sql.Tx, user string, at time.Time) (bool, error) {
	lo, _, err := loadout(tx, user)
	if err != nil || !lo.SecondWind {
		return false, err
	}
	res, err := tx.Exec(`UPDATE users SET second_wind = 1 WHERE id = ? AND second_wind = 0`, user)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	return true, setHP(tx, user, game.SecondWindHP, at)
}

// thorns queues a player's Thorns hit back at the raid boss: game.ThornsChars
// characters of plain damage a Thorns power-up. It lands at once, through
// the poison queue (a hit can't start inside the attack that caused it).
func thorns(tx *sql.Tx, user string, idx int, at time.Time, mut game.Mutator) error {
	lo, _, err := loadout(tx, user)
	if err != nil || lo.Thorns == 0 || mut == game.Arena { // a power-up: nothing in Arena
		return err
	}
	d, _ := game.Damage(game.Msg{Chars: game.ThornsChars * lo.Thorns}, lo, 1, 1, 1)
	if lo.Grid.Has(game.Barbs) {
		d = int64(float64(d) * game.BarbsMult)
	}
	h := fnv.New64a()
	h.Write([]byte("thorns:" + user))
	_, err = tx.Exec(`INSERT INTO poison (user, raid, ladder, due, kind, seed, raid_idx) VALUES (?, ?, ?, ?, 'thorns', ?, ?)`,
		user, d, d, at.Unix(), tickSeed(h.Sum64(), uint64(at.UnixNano())), idx)
	return err
}

// taunt is what the boss says as she hits back at a step, quoted after a
// space (Season 3, U6), or "" if the roster gives her no lines. It's picked
// from the raid and step rather than the fight's random numbers, so adding
// lines changes no roll; the page shows it in a speech bubble.
func taunt(b game.Boss, idx, step int) string {
	h := fnv.New64a()
	fmt.Fprintf(h, "taunt:%d:%d", idx, step)
	if l := b.Look.Line(h.Sum64()); l != "" {
		return fmt.Sprintf(" \"%s\"", l)
	}
	return ""
}

// knockVerbs vary Evelyn's knockout lines.
var knockVerbs = []string{"knocks out", "flattens", "lays out", "sends home", "deletes", "puts down"}

// pickByDamage picks a player, likelier the more damage they've done.
func pickByDamage(rng *rand.Rand, ts []target) target {
	var total int64
	for _, t := range ts {
		total += t.dmg
	}
	n := rng.Int64N(total)
	for _, t := range ts {
		if n < t.dmg {
			return t
		}
		n -= t.dmg
	}
	return ts[len(ts)-1]
}

// reviveAll, when a raid boss dies, puts everyone back at full HP: the
// knocked out and the merely hurt alike (17 Dec 2026, the user: raids died
// faster than regen, so people went into the next one nearly empty).
func reviveAll(tx *sql.Tx, at time.Time) error {
	_, err := tx.Exec(`UPDATE users SET out = 0, hp = -1, hp_at = ? WHERE out = 1 OR hp >= 0`, at.Unix())
	return err
}
