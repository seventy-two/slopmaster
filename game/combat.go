package game

import (
	"hash/fnv"
	"math"
	"math/rand/v2"
)

// Players have levels and hit points. Raid bosses hit back: each time one
// loses another tenth of its HP it attacks everyone who has hurt it, and a
// player knocked out (0 HP) can't hit that boss again until it dies or they
// use a Medkit. Hit points come back on their own (Regen), fast enough to
// shrug off attacks at the channel's usual pace but not a burst of chat,
// which brings the thresholds round faster.

// XP and levels (15 Dec 2026, the user's design): XP comes only from raid
// kills. Every player who hit a raid boss gets RaidKillXP when it dies, the
// top TopHitters by damage twice that. Each level is XPPerLevel more (a flat
// line, so levels keep coming at the pace of raids). Before, XP was all
// raid damage and level only set hit points; now each level is also
// DamagePerPlayerLevel more damage (LevelMult), which replaced weapon tiers.
const (
	RaidKillXP           = 1000
	TopHitters           = 3
	XPPerLevel           = 300
	DamagePerPlayerLevel = 0.10
)

// KillXP is the XP a raid kill gives the hitter in place rank (from 0, by damage).
func KillXP(rank int) int64 {
	if rank < TopHitters {
		return 2 * RaidKillXP
	}
	return RaidKillXP
}

// Level is the level for an amount of XP (1 and up).
func Level(xp int64) int {
	if xp <= 0 {
		return 1
	}
	return 1 + int(xp/XPPerLevel)
}

// LevelXP is the XP a level starts at.
func LevelXP(level int) int64 {
	return int64(XPPerLevel * (level - 1))
}

// LevelMult is a player level's damage multiplier: x1 at level 1, then
// DamagePerPlayerLevel more each level.
func LevelMult(level int) float64 {
	return 1 + DamagePerPlayerLevel*float64(max(0, level-1))
}

// Hit points: BaseHP at level 1, HPPerLevel more each level after.
const (
	BaseHP     = 100
	HPPerLevel = 10
)

// MaxHP is a level's full hit points.
func MaxHP(level int) int { return BaseHP + HPPerLevel*(level-1) }

// RegenSeconds is how long a player takes to heal from nothing to full
// (while not knocked out).
const RegenSeconds = 3 * 60 * 60

// KnockoutSeconds is how long a knockout lasts if the raid boss doesn't
// die first: without it, a channel all knocked out could never finish the
// boss. Players come back at full HP, so the next attack can't knock them
// straight out again. Cut from 8 hours to 4 on 11 Dec 2026 (the user).
const KnockoutSeconds = 4 * 60 * 60

// StillOut says whether a player knocked out at koAt is still out at now.
func StillOut(out bool, koAt, now int64) bool {
	return out && now < koAt+KnockoutSeconds
}

// HPNow is a player's hit points now: stored (with -1 for "full") plus what
// they have regenerated since storedAt, capped at max. Knocked-out players
// don't regenerate until the knockout wears off.
func HPNow(stored float64, storedAt, now int64, maxHP int, out bool) float64 {
	return HPNowBoosted(stored, storedAt, now, maxHP, out, 0, 0)
}

// HPNowBoosted is HPNow with a Booster running from boostFrom to boostTo:
// healing in that window counts RegenMult times.
func HPNowBoosted(stored float64, storedAt, now int64, maxHP int, out bool, boostFrom, boostTo int64) float64 {
	if out {
		if StillOut(out, storedAt, now) {
			return 0
		}
		return float64(maxHP)
	}
	if stored < 0 {
		return float64(maxHP)
	}
	if now > storedAt {
		secs := float64(now - storedAt)
		if overlap := min(now, boostTo) - max(storedAt, boostFrom); overlap > 0 {
			secs += float64(overlap) * (RegenMult - 1)
		}
		stored += float64(maxHP) * secs / RegenSeconds
	}
	return math.Min(float64(maxHP), stored)
}

// Raid bosses attack each time they lose another AttackEvery of their HP
// (at 90%, 80% ... 10%).
const AttackEvery = 10 // percent

// Step is how many attack thresholds a raid boss with hp hit points has
// passed with dmg damage on it (0 to 9; dying isn't one).
func Step(hp, dmg int64) int {
	if hp <= 0 || dmg <= 0 {
		return 0
	}
	return int(min(dmg*100/AttackEvery/hp, 100/AttackEvery-1))
}

// StepPct is the HP left (percent) at which a step's attack comes.
func StepPct(step int) int { return 100 - AttackEvery*step }

// Attack damage: AttackBase on the first raid boss, AttackGrowth times
// more on each after it, times the square root of a variant's HP multiplier.
const (
	AttackBase   = 30
	AttackGrowth = 1.12
)

// AttackDamage is what raid boss idx's attack does to each player.
func AttackDamage(idx int, v Variant) int {
	d := AttackBase * math.Pow(AttackGrowth, float64(idx))
	if vi, ok := variantInfo(v); ok {
		d *= math.Sqrt(vi.HP)
	}
	return int(math.Round(d))
}

// Rage: at a threshold a variant raid boss (never a normal one) may instead
// pick one player, likelier the more they've hurt it, and knock them out
// (a Shield blocks it).
const RageChance = 0.10

// CanRage says whether a boss can fly into a rage.
func (b Boss) CanRage() bool { return b.Variant != Normal }

// Lifesteal: a Vampiric weapon heals VampirePerLevel % of each hit on the
// raid boss a level; each Vampire power-up VampirePowerUp % more.
const (
	VampirePerLevel = 3
	VampirePowerUp  = 5
)

// Heal is the hit points a hit of dmg on the raid boss heals.
func Heal(dmg int64, lo Loadout) float64 {
	return float64(dmg) * float64(max(0, lo.LifestealPct)) / 100
}

// Shop is what slopcoin buys, in the order it's shown.
var Shop = []struct {
	Thing string
	Price int64
}{
	{"medkit", 50}, {"repair", 60}, {"upgrade", 120}, {"gold", 300},
	{"redkey", 50}, {"orangekey", 50}, {"crowbar", 50},
}

// The daily deal (16 Dec 2026, review 3): one power-up or artefact a day,
// the same for everyone, at DealMult times what it sells for, one each.
const (
	DealMult       = 20
	DealPowerUpPct = 0.6 // the rest of the days, an artefact
)

// DailyDeal is the deal on a day ("2026-12-16") and its price.
func DailyDeal(day string) (string, int64) {
	h := fnv.New64a()
	h.Write([]byte("deal:" + day))
	r := rand.New(rand.NewPCG(h.Sum64(), 0xdea1))
	var id string
	if r.Float64() < DealPowerUpPct {
		id = pick(r, powerUpTable)
	} else {
		id = pick(r, artefactTable)
	}
	return id, DealMult * thingCoins[id]
}

// Price is what the shop charges for a thing, or 0 if it doesn't sell it.
func Price(thing string) int64 {
	for _, s := range Shop {
		if s.Thing == thing {
			return s.Price
		}
	}
	return 0
}
