package game

import (
	"fmt"
	"math"
	"strings"
)

// Boss is one boss as it stands: who it is, its hit points and weakness,
// and the variant it spawned as.
type Boss struct {
	ID      string  `json:"id"` // names its sprite
	Name    string  `json:"name"`
	HP      int64   `json:"hp"`
	Traits  Traits  `json:"traits"`            // rolled each spawn
	Blurb   string  `json:"blurb,omitempty"`   // flavour: a joke at their expense, on the boss card
	History string  `json:"history,omitempty"` // who they were, on hover
	Variant Variant `json:"variant,omitempty"`
	Mutator Mutator `json:"mutator,omitempty"` // raid bosses only (M3)
	Luck    float64 `json:"-"`                 // extra drop luck (variants)
	Pet     *PetDef `json:"-"`                 // the pet only this boss drops, if any
	Look    Look    `json:"-"`                 // title, colour and lines (Season 3)
}

// Look is how a boss is presented (Season 3, U3/U4/U6): all optional, so an
// older roster without them still works.
type Look struct {
	Title  string   `json:"title,omitempty"`  // "The Steel Shogun", over the name
	Colour string   `json:"colour,omitempty"` // "#e0344a": her portrait frame, title and feed name
	Lines  []string `json:"lines,omitempty"`  // short taunts, said when she hits back
	// Verbs are her knockout verbs; "%s" is who she knocked out ("freezes
	// %s solid"), or they follow the verb ("ratios").
	Verbs []string `json:"verbs,omitempty"`
}

// KnockLine is "<verb> <who>" for one of the boss's knockout verbs, picked
// by i (any number: it wraps), or generic[i] when she has none of her own.
func (l Look) KnockLine(i int, generic []string, who string) string {
	verbs := l.Verbs
	if len(verbs) == 0 {
		verbs = generic
	}
	v := verbs[((i%len(verbs))+len(verbs))%len(verbs)]
	if strings.Contains(v, "%s") {
		return fmt.Sprintf(v, who)
	}
	return v + " " + who
}

// Line is one of her taunts, picked by i (it wraps); "" if she has none.
func (l Look) Line(i uint64) string {
	if len(l.Lines) == 0 {
		return ""
	}
	return l.Lines[i%uint64(len(l.Lines))]
}

// The wall (Season 2, S10): the ladder is cheap up to the wall, each boss
// LadderRate (a tier's step) tougher than the last, so it costs about the
// same typing as the one before for a player keeping their weapon current.
// Past the wall each boss is WallRate tougher again. The wall starts at
// boss WallStart and every raid kill moves it WallPerRaid bosses on, for
// everyone: blitz the ladder to tool up, then the raid is the fight.
// (Season 1 was x1.05 a boss with no wall, and the strongest players pulled
// away without limit.)
const (
	LadderBaseHP = 200
	LadderRate   = TierStep
	WallRate     = 1.20
	WallStart    = 10
	WallPerRaid  = 2 // 5 until the Season 2 review (T7): it raced 30-95 bosses a day
)

// Wall is the last easy ladder boss (numbered from 1) once raidKills raid
// bosses have died.
func Wall(raidKills int) int { return WallFrom(WallStart, 0, raidKills) }

// WallFrom is the wall at raid idx when it was at base at raid baseIdx
// (the wall's pace changed mid-season: it carries on from where it was).
func WallFrom(base, baseIdx, idx int) int { return base + WallPerRaid*max(0, idx-baseIdx) }

// LadderHP is ladder boss b's (from 1) hit points with the wall at wall,
// before any variant.
func LadderHP(b, wall int) int64 {
	hp := LadderBaseHP * math.Pow(LadderRate, float64(b-1))
	return roundLadderHP(hp * math.Pow(WallRate, float64(max(0, b-wall))))
}

// Ladder is ladder boss n (from 0) with the wall at wall, before any variant.
func Ladder(n, wall int) Boss {
	var d BossDef
	if len(roster.Pool) > 0 {
		d = poolPick(roster.Pool, ladderSalt, n)
	} else {
		d = roster.Ladder[n%len(roster.Ladder)]
	}
	return Boss{ID: d.ID, Name: named(d, n), HP: LadderHP(n+1, wall), Blurb: d.Blurb, History: d.History, Pet: d.Pet, Look: d.Look}
}

// RaidBaseHP is a raid boss at size 1. Every raid boss is this times its
// size (raids.power), which the last fight sets (NextRaidSize), times its
// variant.
const RaidBaseHP = 5000

// Raid is raid boss n (from 0), shared by the whole channel, at size 1
// and before any variant.
func Raid(n int) Boss {
	var d BossDef
	if len(roster.Pool) > 0 {
		d = poolPick(roster.Pool, raidSalt, n)
	} else {
		d = roster.Raid[n%len(roster.Raid)]
	}
	return Boss{ID: d.ID, Name: named(d, n), Blurb: d.Blurb, History: d.History, Pet: d.Pet, Look: d.Look, HP: RaidBaseHP}
}

// Tiring (Season 2, S4, the user: a raid boss is dead by 4 hours old): from
// TireFrom seconds old a raid boss loses hit points evenly until TireTo,
// when it has none left and dies to the next hit of any size. Damage
// already on it stays. A boss dies only when hit, so a silent server keeps
// its boss.
const (
	TireFrom = 3 * 60 * 60
	TireTo   = 4 * 60 * 60
)

// Chat time (Season 3, R1, the user's yes): a raid boss ages only while
// people are chatting. Each gap between messages from people (not bots,
// not voice) counts ChatGapSecs at most, so a quiet night or weekend no
// longer runs a boss down. Tiring (TireFrom, TireTo) and sizing
// (NextRaidSize) both use this clock.
const ChatGapSecs = 10 * 60

// ChatClock is the chat clock at now, when it read clock at the last
// message from a person, at last.
func ChatClock(clock, last, now int64) int64 { return clock + min(max(0, now-last), ChatGapSecs) }

// RaidArrivalSecs: a new raid boss arrives this long after the last one died
// (the Season 2 review, T6), so a kill has its moment on the page and one
// message is one raid kill at most. Raid damage in that minute is lost.
const RaidArrivalSecs = 60

// Fatigue is the share of its hit points a raid boss age seconds old still has.
func Fatigue(age int64) float64 { return FatigueFrom(age, TireFrom) }

// FatigueFrom is Fatigue for a boss that starts tiring from seconds old
// (Sudden Death starts sooner).
func FatigueFrom(age, from int64) float64 {
	switch {
	case age <= from:
		return 1
	case age >= TireTo:
		return 0
	}
	return float64(TireTo-age) / float64(TireTo-from)
}

// Tired is the boss as it is age seconds after it spawned (at least 1 HP).
func (b Boss) Tired(age int64) Boss {
	if f := FatigueFrom(age, b.TireFromSecs()); f < 1 {
		b.HP = max(1, int64(math.Floor(float64(b.HP)*f)))
	}
	return b
}

// Raid sizes (Season 2, S5, the user's target: a raid boss kill every 3 to
// 4 hours). The next boss is sized by how the last fight went, by one
// smooth rule (the Season 2 review, T5; it was steps of x2 / x1.5 / x1.3 /
// x1.2 by the hour, and x0.5 at most for a timeout, which let a burst kill
// six bosses before the size caught up and took two timeouts to come back
// down):
//
//	next = this x RaidOnTarget x damage done x RaidTargetHours / hours it lasted
//
// counting RaidLeastHours at least and TireTo at most (of chat time, R1), kept between RaidSizeMin
// and RaidSizeMax times this one. Since Season 3 (R3) the damage done is
// counted in plain bosses of this size, so a Mecha's (x2 HP) full kill is
// 2, and Vorpal and Thunderclap's slices are left out; the steps were x0.25
// to x4, which swung x0.25, x0.25, x4 in a row. RaidOnTarget is about what a
// raid kill's move of the wall adds to a player's damage (T7: 1.2 when the
// wall moved 5).
const (
	RaidOnTarget    = 1.1
	RaidTargetHours = 3.5
	RaidSizeMin     = 0.5
	RaidSizeMax     = 2.0
	// RaidLeastHours: a few minutes' burst (a Vorpal or two) isn't a pace
	// anyone keeps up, so a quicker kill counts as this long (22 Dec 2026).
	RaidLeastHours = 1.0
)

// NextRaidSize is how much bigger (or smaller) the next raid boss is than
// one that died age seconds old with done plain bosses' worth of damage
// taken off by players (1 for all of a plain boss; a Mecha killed outright
// is 2). A boss that only died because it tired shrinks (B4: one 5% done
// that fell over at 3 h 57 m used to grow x1.2).
func NextRaidSize(age int64, done float64) float64 {
	hours := math.Max(RaidLeastHours, math.Min(float64(age)/3600, TireTo/3600))
	x := RaidOnTarget * math.Max(0, done) * RaidTargetHours / hours
	return math.Max(RaidSizeMin, math.Min(RaidSizeMax, x))
}

// Scaled is the boss with its hit points multiplied by m (a raid boss's
// size: see NextRaidSize). m of 0 or less leaves it alone.
func (b Boss) Scaled(m float64) Boss {
	if m > 0 && m != 1 {
		b.HP = roundHP(float64(b.HP) * m)
	}
	return b
}

// HPCap is the most hit points any boss has, well short of the int64 limit
// (Season 2, S14: Season 1's numbers were heading for it). 1e18 until the
// Season 2 review (B3): a hit near that, times poison or Opener, still
// overflowed.
const HPCap = 1e16

// roundHP keeps two significant figures, so hit points read cleanly.
// roundLadderHP rounds to three significant figures: at x1.05 a boss, two
// would give neighbouring bosses the same HP.
func roundLadderHP(hp float64) int64 {
	hp = math.Min(hp, HPCap)
	mag := math.Pow(10, math.Floor(math.Log10(hp))-2)
	return int64(math.Round(hp/mag) * mag)
}

func roundHP(hp float64) int64 {
	hp = math.Min(hp, HPCap)
	if hp < 100 {
		return int64(math.Round(hp))
	}
	mag := math.Pow(10, math.Floor(math.Log10(hp))-1)
	return int64(math.Round(hp/mag) * mag)
}
