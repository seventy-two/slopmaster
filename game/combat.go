package game

import (
	"hash/fnv"
	"math"
	"math/bits"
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
// top TopHitters by damage TopBonusXP more, and anyone under half the top
// hitter's level CatchUpMult times it all (Season 2, S7: it was double for
// the top three, which only widened the gap). Each level is XPPerLevel more (a flat
// line, so levels keep coming at the pace of raids). Before, XP was all
// raid damage and level only set hit points; now each level is also
// DamagePerPlayerLevel more damage (LevelMult), which replaced weapon tiers.
const (
	RaidKillXP           = 1000
	TopHitters           = 3
	TopBonusXP           = 250
	CatchUpMult          = 2
	XPPerLevel           = 300
	DamagePerPlayerLevel = 0.10
)

// A raid boss dead within FastKillSecs of arriving pays FastKillXPShare of
// the XP (the Season 2 review, T8: six kills in five minutes were worth 25
// levels to whoever was online). Catch-up doubling still applies.
const (
	FastKillSecs    = 10 * 60
	FastKillXPShare = 4 // a quarter
)

// KillXP is the XP a raid kill gives a hitter in place rank (from 0, by
// damage; -1 for no place, as bots get) at level, when the highest-level
// hitter is on topLevel; fast is a boss dead inside FastKillSecs.
func KillXP(rank, level, topLevel int, fast bool) int64 {
	xp := int64(RaidKillXP)
	if rank >= 0 && rank < TopHitters {
		xp += TopBonusXP
	}
	if fast {
		xp /= FastKillXPShare
	}
	if 2*level < topLevel {
		xp *= CatchUpMult
	}
	return xp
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
	return HPNowAt(stored, storedAt, now, maxHP, float64(maxHP)/RegenSeconds, out, boostFrom, boostTo)
}

// HPNowAt is HPNowBoosted healing perSec hit points a second. The Slop
// Grid's extra max HP doesn't raise it: healing goes by the level's own.
func HPNowAt(stored float64, storedAt, now int64, maxHP int, perSec float64, out bool, boostFrom, boostTo int64) float64 {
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
		stored += perSec * secs
	}
	return math.Min(float64(maxHP), stored)
}

// Raid bosses attack each time they lose another AttackEvery of their HP
// (at 90%, 80% ... 10%).
const AttackEvery = 10 // percent

// Step is how many attack thresholds a raid boss with hp hit points has
// passed with dmg damage on it (0 to 9; dying isn't one).
func Step(hp, dmg int64) int {
	const last = 100/AttackEvery - 1
	if hp <= 0 || dmg <= 0 {
		return 0
	}
	if dmg >= hp {
		return last
	}
	// dmg x 10 / hp in 128 bits: dmg*100 overflowed int64 once a boss
	// passed 9.2e16 HP (B3).
	hi, lo := bits.Mul64(uint64(dmg), 100/AttackEvery)
	q, _ := bits.Div64(hi, lo, uint64(hp))
	return int(min(q, last))
}

// StepPct is the HP left (percent) at which a step's attack comes.
func StepPct(step int) int { return 100 - AttackEvery*step }

// Sweeps (Season 2, S1): an attack takes a share of each player's own max
// HP, SweepBase before the first threshold and SweepStep more at each,
// times the square root of a variant's HP multiplier, at most SweepMax. It
// can never knock out a player at full HP in one go. (It was a flat
// 30 x 1.12^raid, which outgrew everyone's HP by raid 36.)
const (
	SweepBase = 0.23
	SweepStep = 0.02
	SweepMax  = 0.75
)

// Early raids hit softer (17 Dec 2026, the user: before Vampire or Lucky
// the first raids cost too many Medkits): sweeps start at SweepRampStart
// of their size and grow SweepRampPer with each raid kill, full size from
// the 11th raid boss (after 10 kills).
const (
	SweepRampStart = 0.3
	SweepRampPer   = 0.07
)

// SweepRamp is the sweep size multiplier with kills raid bosses killed
// before this one.
func SweepRamp(kills int) float64 {
	return math.Min(1, SweepRampStart+SweepRampPer*float64(max(0, kills)))
}

// SweepShare is the share of a player's max HP the attack at threshold
// step (1 at 90% ... 9 at 10%) takes, with kills raid bosses killed before
// this one.
func SweepShare(step int, v Variant, kills int) float64 {
	s := (SweepBase + SweepStep*float64(step)) * SweepRamp(kills)
	if vi, ok := variantInfo(v); ok {
		s *= math.Sqrt(vi.HP)
	}
	return math.Min(SweepMax, s)
}

// AttackCap is how much more than its share of a player's own level's hit
// points an attack can take, for players below the boss's level.
const AttackCap = 1.25

// RaidLevel is the level a raid boss fights at: the average level of the
// people who fought the last one, each counted by the damage they did, so a
// few new players passing by don't make it softer on everyone else.
func RaidLevel(levels []int, dmg []int64) int {
	var sum, w float64
	for i, l := range levels {
		sum += float64(l) * float64(dmg[i])
		w += float64(dmg[i])
	}
	if w <= 0 {
		return 0
	}
	return max(1, int(math.Round(sum/w)))
}

// AttackHP is the hit points an attack takes off a player of a level (22 Dec
// 2026, the user: real damage again, so max HP means something). share is of
// a player at the boss's own level: above it the same hit hurts less, below
// it more, up to AttackCap times the share of what their level has. A boss
// with no level (0: the first of a season) hits at the player's own.
func AttackHP(share float64, bossLevel, level int) float64 {
	own := share * float64(MaxHP(level))
	if bossLevel <= 0 {
		return own
	}
	return math.Min(share*float64(MaxHP(bossLevel)), AttackCap*own)
}

// Rage: at a threshold a variant raid boss (never a normal one) may instead
// pick one player, likelier the more they've hurt it, and knock them out
// (a Shield blocks it).
const RageChance = 0.10

// CanRage says whether a boss can fly into a rage.
func (b Boss) CanRage() bool { return b.Variant != Normal }

// Lifesteal (Season 2, S2): each tenth of the raid boss a hit takes off
// heals LifestealPct % of the hitter's max HP. A Vampiric weapon gives
// VampirePerLevel a level, each Vampire power-up VampirePowerUp (doubled from
// 3 and 5 on 17 Dec 2026, the user: too weak, then doubled again). (It healed
// a share of raw damage, millions of HP a hit once raids grew.)
const (
	VampirePerLevel = 12
	VampirePowerUp  = 20
)

// Heal is the hit points a hit of dmg on a raid boss of bossHP heals a
// player with maxHP.
func Heal(dmg, bossHP int64, maxHP int, lo Loadout) float64 {
	if bossHP <= 0 || dmg <= 0 {
		return 0
	}
	tenths := float64(dmg) / (float64(bossHP) / (100 / AttackEvery))
	h := float64(maxHP) * float64(max(0, lo.LifestealPct)) / 100 * tenths
	if lo.Grid.Has(Bloodthirst) {
		h *= BloodthirstMult
	}
	return h
}

// Overheat (Season 3, R4, the user's yes): one player can take at most
// OverheatShare of a raid boss's full hit points in any OverheatSecs. Past
// that their gun has overheated on the raid: the rest of their damage still
// hits their own boss, and Vorpal, Mega Vorpal and Thunderclap slices cut
// through. Rally's extra counts against whoever it's credited to. In Season
// 2 one player did 90% or more of 16 of 46 raid bosses; now a boss can't
// die faster than 100 minutes to one player, 50 to two.
const (
	OverheatShare = 0.10
	OverheatSecs  = 10 * 60
)

// OverheatCap is the most raid damage one player deals to a boss of hp
// (as it spawned) in OverheatSecs; at least 1.
func OverheatCap(hp int64) int64 { return max(1, int64(float64(hp)*OverheatShare)) }

// The minimum hit (Season 3, R5, the user's yes): each character a person
// (not a bot) types does at least 1/MinHitChars of the raid boss's full hit
// points, so a newcomer's message shows on the card: 30 characters is at
// least 0.0015%. Whatever a gun does above that is unchanged.
//
// 20,000 -> 2,000,000 (22 Dec 2026, the user): at 20,000 it outgrew every gun
// once bosses reached billions, and as it grows with the boss, the bosses
// doubled without end. It's now about a tenth of a good gun's hit.
const MinHitChars = 2_000_000

// MinRaidHit is the least raid damage a person's message of chars counted
// characters does to a raid boss of hp (as it spawned).
func MinRaidHit(hp int64, chars int) int64 {
	return int64(float64(hp) * float64(max(0, chars)) / MinHitChars)
}

// Rally (Season 2, S6): each other person (not a bot) who has hurt the raid
// boss, isn't knocked out and has chatted in the last RallyWindow seconds
// adds RallyPerPlayer to your raid damage, up to RallyMax.
const (
	RallyPerPlayer = 0.10
	RallyMax       = 0.50
	RallyWindow    = 60 * 60
)

// Rally is the raid damage bonus (0.1 = +10%) from n others rallying.
func Rally(n int) float64 { return math.Min(RallyMax, RallyPerPlayer*float64(n)) }

// Shop is what slopcoin buys, in the order it's shown.
var Shop = []struct {
	Thing string
	Price int64
}{
	// Medkits 50 -> 250 (Season 3, R8): hit points should matter.
	{"medkit", 250}, {"repair", 60}, {"upgrade", 120}, {"gold", 300},
	// The Extractor (the Season 2 review, T9; 45,000 from 20 Dec 2026, the user:
	// dearer than an Epic Power-up Chest, being a chest you choose from), the
	// paid way out of a stale gun's power-ups.
	{"extractor", 45000},
	{"redkey", 50}, {"orangekey", 50}, {"crowbar", 50},
	{"artchest", 5000}, {"pupchest", 5000}, {"crate", 5000},
	{"crate7", 15000}, {"crate8", 40000}, {"crate9", 150000},
	{"pupchest2", 15000}, {"pupchest3", 40000}, {"artchest2", 10000}, {"artchest3", 25000},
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

// RaidPostEvery: Evelyn posts a raid kill to Discord only for every fifth
// raid boss (18 Dec 2026, the user).
var RaidPostEvery = 5
