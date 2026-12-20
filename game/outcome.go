package game

import "math"

// Raid outcomes (Season 3, R2, the user's yes): a raid boss pays by the
// share of it, as it spawned, that players took off before it died. In
// Season 2 one that tired out with 0.2% done paid like any kill: full XP and
// loot, and the wall moved on. Now:
//
//   - KilledShare or more: killed, everything as before;
//   - WoundedShare to KilledShare: wounded, half the XP and the wall moves
//     half as far, loot as before;
//   - under WoundedShare: it got away, XP times the share done, one extra
//     each and no weapon, and the wall stays.
type RaidOutcome string

const (
	Killed  RaidOutcome = "killed"
	Wounded RaidOutcome = "wounded"
	Escaped RaidOutcome = "escaped"
)

// The outcome lines: KilledShare because a boss killed on target is already
// tiring when it dies.
const (
	KilledShare  = 0.6
	WoundedShare = 0.3
)

// OutcomeOf is how a raid boss ended with done (0-1) of it taken off.
func OutcomeOf(done float64) RaidOutcome {
	switch {
	case done >= KilledShare:
		return Killed
	case done >= WoundedShare:
		return Wounded
	}
	return Escaped
}

// XP is the XP an outcome pays of a full kill's xp, done taken off.
func (o RaidOutcome) XP(xp int64, done float64) int64 {
	switch o {
	case Wounded:
		return xp / 2
	case Escaped:
		return int64(math.Floor(float64(xp) * math.Max(0, math.Min(1, done))))
	}
	return xp
}

// WallMove is how many bosses an outcome moves the ladder's wall.
func (o RaidOutcome) WallMove() int {
	switch o {
	case Wounded:
		return WallPerRaid / 2
	case Escaped:
		return 0
	}
	return WallPerRaid
}

// EscapedLoot is what a hitter gets from a raid boss that got away: one
// extra, no weapon.
func EscapedLoot(r RNG, cursed bool) []Item { return []Item{RollExtra(r, true, cursed)} }
