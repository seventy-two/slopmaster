// Package game holds Slopmaster's rules: how much damage a chat message does,
// the bosses' hit points, and the loot they drop. It is pure: no I/O, and all
// randomness comes from the caller's RNG, so a message always rolls the same.
package game

import "math"

// RNG is the randomness the rules need; *math/rand/v2.Rand satisfies it.
type RNG interface {
	Float64() float64
	IntN(n int) int
}

// Msg is a counted chat message, as far as damage is concerned.
type Msg struct {
	Chars int  // characters that count (see CountChars)
	Reply bool // a reply to another message
}

// Message lengths for the Short and Long bonuses and weaknesses.
// In #idiots about a fifth of messages are short and one in 25 long.
const (
	ShortMax = 10 // a message under this many characters is short
	LongMin  = 80 // a message of at least this many characters is long
)

// IsShort says whether the message counts as short.
func (m Msg) IsShort() bool { return m.Chars < ShortMax }

// IsLong says whether the message counts as long.
func (m Msg) IsLong() bool { return m.Chars >= LongMin }

// Crits: every hit has BaseCrit % chance to do BaseCritDamage % damage.
const (
	BaseCrit       = 5
	BaseCritDamage = 200
)

// CritChance is the % chance a message crits: the base, crit power-ups and
// Keen, times Focus while it runs. Deadeye (AlwaysCrit) makes it every one.
func CritChance(lo Loadout) float64 {
	c := float64(BaseCrit+lo.CritPct) + lo.Grid.Crit
	if lo.CritChanceMult > 0 {
		c *= lo.CritChanceMult
	}
	if lo.AlwaysCrit {
		return 100
	}
	return math.Min(100, c)
}

// Damage is what a message does to a boss, given the player's loadout and
// any artefact boost (1, 2 or 3). critRoll (0..1) decides a crit, so the
// raid and ladder hits of one message crit together. critMult scales what a
// crit adds (the boss's weakness to or resistance of crits; 0 counts as 1).
func Damage(m Msg, lo Loadout, critMult float64, critRoll float64, boost int) (dmg int64, crit bool) {
	if m.Chars <= 0 {
		return 0, false
	}
	// Padding counts a short message as longer.
	d := float64(max(m.Chars, lo.MinChars)) * lo.GunMult()
	if lo.LevelMult > 0 {
		d *= lo.LevelMult
	}
	if lo.TierMult > 0 {
		d *= lo.TierMult
	}
	if lo.AlwaysCrit || critRoll*100 < CritChance(lo) {
		crit = true
		if critMult <= 0 {
			critMult = 1
		}
		extra := (100*lo.CritDamageMult() - 100) * critMult
		d = d * (100 + extra) / 100
	}
	d *= float64(max(1, boost))
	dmg = int64(math.Round(d))
	if dmg < 1 {
		dmg = 1
	}
	return dmg, crit
}
