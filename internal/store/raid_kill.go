package store

import (
	"database/sql"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// killRaid ends raid idx: everyone who hit it rolls loot by their share of
// the damage (a variant's luck on top), the finisher (whose hit killed it)
// gets one extra more, and the next boss arrives, perhaps as a variant. It
// returns the next boss.
func killRaid(tx *sql.Tx, idx int, boss game.Boss, finisher string, rng *rand.Rand, at time.Time) (game.Boss, error) {
	var firstBlood string
	var wasMut game.Mutator
	if err := tx.QueryRow(`SELECT first_blood, mutator FROM raids WHERE idx = ?`, idx).Scan(&firstBlood, &wasMut); err != nil {
		return game.Boss{}, err
	}
	// Only those who hurt it (a Medic's revives alone make a row too).
	rows, err := tx.Query(`SELECT r.user, u.name, r.dmg, u.bot, r.msgs, r.best, r.revives, r.sweeps FROM raid_dmg r JOIN users u ON u.id = r.user
		WHERE r.raid = ? AND r.dmg > 0 ORDER BY r.dmg DESC, r.user`, idx)
	if err != nil {
		return game.Boss{}, err
	}
	type hitter struct {
		id, name string
		dmg      int64
		bot      bool
	}
	var hitters []hitter
	var fighters []fighter // people, for the awards
	var total int64
	for rows.Next() {
		var h hitter
		var f fighter
		if err := rows.Scan(&h.id, &h.name, &h.dmg, &h.bot, &f.msgs, &f.best, &f.revives, &f.sweeps); err != nil {
			rows.Close()
			return game.Boss{}, err
		}
		hitters = append(hitters, h)
		total += h.dmg
		if !h.bot {
			f.id, f.name, f.dmg, f.first = h.id, h.name, h.dmg, h.id == firstBlood
			fighters = append(fighters, f)
		}
	}
	rows.Close()
	awards := raidAwards(fighters)
	if len(fighters) >= game.BigKillPlayers { // a daily job (M6)
		for _, f := range fighters {
			if err := jobDone(tx, f.id, game.JobBigKill, 1, at); err != nil {
				return game.Boss{}, err
			}
		}
	}
	// Last Man Standing (M3): everyone still on their feet at the kill.
	if wasMut == game.LastMan {
		for _, f := range fighters {
			v, err := loadVitals(tx, f.id, at)
			if err != nil {
				return game.Boss{}, err
			}
			if !v.out {
				awards = append(awards, Award{Award: AwardLastMan, Name: f.name, ID: f.id})
			}
		}
	}

	var top []TopHit
	var drops []Drop
	// A boss dead inside ten minutes of arriving pays a quarter of the XP
	// (T8). Ten minutes of chat time (R1), like its age.
	age, err := raidAge(tx, idx, at)
	if err != nil {
		return game.Boss{}, err
	}
	fast := age < game.FastKillSecs
	// How it ended (R2): killed, wounded or got away, by the share of it as
	// it spawned that players took off.
	var size float64
	var was game.Variant
	var slices int64
	if err := tx.QueryRow(`SELECT power, variant, slices FROM raids WHERE idx = ?`, idx).Scan(&size, &was, &slices); err != nil {
		return game.Boss{}, err
	}
	spawned := game.Raid(idx).With(was).Scaled(size).Mutated(wasMut)
	done := 1.0
	if spawned.HP > 0 {
		done = math.Min(1, float64(total)/float64(spawned.HP))
	}
	outcome := game.OutcomeOf(done)
	if outcome == game.Escaped {
		awards = nil // nothing is paid for a boss that got away
	}
	// The highest level among the hitters, for the catch-up XP.
	levels := map[string]int{}
	xpBefore := map[string]int64{}
	topLevel := 1
	for _, h := range hitters {
		var xp int64
		if err := tx.QueryRow(`SELECT xp FROM users WHERE id = ?`, h.id).Scan(&xp); err != nil {
			return game.Boss{}, err
		}
		levels[h.id] = game.Level(xp)
		xpBefore[h.id] = xp
		topLevel = max(topLevel, levels[h.id])
	}
	// The levels everyone leaves with, and what they did: the next boss's level.
	var ranks, botRanks []int
	var did, botDid []int64
	rank := 0 // among people: a bot never takes a top-three bonus from one
	for i, h := range hitters {
		if i < 3 {
			top = append(top, TopHit{h.name, h.dmg})
		}
		lo, cursed, err := loadout(tx, h.id)
		if err != nil {
			return game.Boss{}, err
		}
		tier, err := tierOf(tx, h.id)
		if err != nil {
			return game.Boss{}, err
		}
		// Everyone who hit it gets the same XP, the top three people a
		// little more, anyone far behind double.
		place := -1
		if !h.bot {
			place = rank
			rank++
		}
		xp := outcome.XP(game.KillXP(place, levels[h.id], topLevel, fast), done)
		if _, err := tx.Exec(`UPDATE users SET xp = xp + ? WHERE id = ?`, xp, h.id); err != nil {
			return game.Boss{}, err
		}
		if after := game.Level(xpBefore[h.id] + xp); h.bot {
			botRanks, botDid = append(botRanks, after), append(botDid, h.dmg)
		} else {
			ranks, did = append(ranks, after), append(did, h.dmg)
		}
		// A boss that got away gives one extra each and nothing more: no
		// weapon, and no Finisher or award extras (R2).
		if outcome == game.Escaped {
			for _, it := range game.EscapedLoot(rng, cursed) {
				if _, err := addItem(tx, h.id, it, boss.Name, at); err != nil {
					return game.Boss{}, err
				}
				drops = append(drops, dropOf(h.name, it))
			}
			continue
		}
		loot := game.RaidLoot(rng, float64(h.dmg)/float64(total), lo.Trophy, boss, cursed, tier)
		if h.id == finisher {
			// Finisher (16 Dec 2026, review 3): the killing blow, one extra more.
			loot = append(loot, game.RollExtra(rng, true, cursed))
		}
		for _, a := range awards { // and one more for each award (M2)
			if a.ID == h.id {
				loot = append(loot, game.RollExtra(rng, true, cursed))
			}
		}
		for _, it := range loot {
			if _, err := addItem(tx, h.id, it, boss.Name, at); err != nil {
				return game.Boss{}, err
			}
			drops = append(drops, dropOf(h.name, it))
		}
	}
	// Key Spheres for the Slop Grid, to everyone who fought a variant that
	// went down, whatever their damage.
	if outcome != game.Escaped {
		var ids, names []string
		for _, h := range hitters {
			ids, names = append(ids, h.id), append(names, h.name)
		}
		if err := raidSpheres(tx, idx, boss.Name, was, ids, names, at); err != nil {
			return game.Boss{}, err
		}
	}
	// Named in the kill post, unless a bot or someone on autopilot (the user:
	// they're only mentioned for Mythic+ raid loot).
	finishedBy := ""
	if q, err := isQuiet(tx, finisher); err != nil {
		return game.Boss{}, err
	} else if !q {
		finishedBy, _ = playerName(tx, finisher)
	}
	// A dead boss's dmg is its hit points as it spawned, not what was left
	// of it after tiring (B5), so the season's biggest boss reads true.
	if _, err := tx.Exec(`UPDATE raids SET dmg = ?, ended = ? WHERE idx = ?`, spawned.HP, at.Unix(), idx); err != nil {
		return game.Boss{}, err
	}
	if err := reviveAll(tx, at); err != nil {
		return game.Boss{}, err
	}
	// The wall moves by how it ended (R2): from here on it carries on from
	// where it stands, a kill at a time.
	wall, err := wallAt(tx, idx)
	if err != nil {
		return game.Boss{}, err
	}
	if err := setMeta(tx, "wall_base", fmt.Sprintf("%d,%d", wall+outcome.WallMove(), idx+1)); err != nil {
		return game.Boss{}, err
	}
	// The next raid boss is sized by how this fight went (Season 2, S5):
	// how long it took, and how much damage players did, in sizes of a
	// plain boss of this size (R3, B2: a Mecha killed on time shows the
	// players can take twice the boss), leaving out Vorpal and Thunderclap's
	// slices (R3: luck shouldn't make the next boss bigger) and
	// the minimum hit (it grows with the boss, so they doubled for ever).
	plain := game.Raid(idx).Scaled(size).HP
	if wasMut == game.Arena { // guns without power-ups: a plain Arena boss is the measure
		plain = game.Raid(idx).Scaled(size).Mutated(game.Arena).HP
	}
	power := max(1, size*game.NextRaidSize(age, float64(max(0, total-slices))/float64(plain)))
	if resize, err := takeRaidResize(tx); err != nil {
		return game.Boss{}, err
	} else if resize > 0 {
		power = resize
	}
	power = min(power, game.HPCap/(game.RaidBaseHP*4)) // never near the int64 limit, even as a Void
	v := game.RollVariant(rng)
	if game.StrongRaid(idx + 1) {
		v = game.RollStrongVariant(rng)
	}
	traits := rollTraits(rng)
	mut := rollMutator(rng) // one in three bends the rules (M3)
	// It arrives a minute later (T6), and is counted from then, on the wall
	// clock and the chat clock.
	clock, _, err := chatClock(tx, at)
	if err != nil {
		return game.Boss{}, err
	}
	if len(ranks) == 0 { // only the bots fought it
		ranks, did = botRanks, botDid
	}
	if _, err := tx.Exec(`INSERT INTO raids (idx, started, clock_start, variant, power, traits, mutator, level) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		idx+1, at.Unix()+raidArrival(), clock+raidArrival(), v, power, traits.Encode(), mut, game.RaidLevel(ranks, did)); err != nil {
		return game.Boss{}, err
	}
	next := game.Raid(idx + 1).With(v).Scaled(power).Mutated(mut)
	next.Traits = traits
	// Discord hears about every RaidPostEvery-th raid boss only (18 Dec
	// 2026, the user).
	loud := (idx+1)%game.RaidPostEvery == 0
	if err := addKill(tx, kill{"raid", idx, boss.Name, "", top, drops, loud, idx + 1, v, finishedBy, awards, outcome, done}, at); err != nil {
		return game.Boss{}, err
	}
	// The wall has moved on: bosses it made cheaper than the damage already
	// on them die now, loot and all.
	if _, err := catchUp(tx, at); err != nil {
		return game.Boss{}, err
	}
	return next, nil
}
