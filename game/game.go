// Package game holds Slopmaster's rules: how much damage a chat message does,
// the bosses' hit points, and the loot they drop. It is pure: no I/O, and all
// randomness comes from the caller's RNG, so a message always rolls the same.
package game

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
)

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
	c := float64(BaseCrit + lo.CritPct)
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
	pct := max(10, 100+lo.DamagePct) // a cursed weapon never takes it below 10%
	// Padding counts a short message as longer.
	d := float64(max(m.Chars, lo.MinChars)) * float64(pct) / 100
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
		extra := float64(BaseCritDamage+lo.CritDmgPct-100) * critMult
		d = d * (100 + extra) / 100
	}
	d *= float64(max(1, boost))
	dmg = int64(math.Round(d))
	if dmg < 1 {
		dmg = 1
	}
	return dmg, crit
}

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

// PetDef is a boss's pet: a cosmetic only that boss drops, very rarely.
type PetDef struct {
	ID    string `json:"id"` // names its sprite
	Name  string `json:"name"`
	Blurb string `json:"blurb,omitempty"`
}

// BossDef is a roster entry: who a boss is. Hit points come from where it
// stands on the ladder or in the raids, not from the roster.
type BossDef struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`              // "%d" is replaced with the boss's number
	Blurb   string  `json:"blurb,omitempty"`   // flavour text, shown on the boss card
	History string  `json:"history,omitempty"` // why they're evil, shown on hover
	Pet     *PetDef `json:"pet,omitempty"`
	Look
}

// Roster is who the bosses are: everyone's own line in order (repeating
// after the end, harder each time round), and the raid bosses in rotation.
//
// Pool, if set, replaces both (16 Dec 2026, the user): ladder and raid
// bosses alike are drawn from every boss in a shuffled order, a fresh
// shuffle each time round (see poolPick).
type Roster struct {
	Ladder []BossDef `json:"ladder,omitempty"`
	Raid   []BossDef `json:"raid,omitempty"`
	Pool   []BossDef `json:"pool,omitempty"`
}

// poolPick is the pool boss at place n of a line (salt tells the ladder and
// the raids apart). Each pass through the pool is its own fixed shuffle, so
// boss n is always the same one; a pass never starts with the boss the last
// one ended on.
func poolPick(pool []BossDef, salt uint64, n int) BossDef {
	l := len(pool)
	perm := func(cycle int) []int {
		p := rand.New(rand.NewPCG(salt, uint64(cycle))).Perm(l)
		return p
	}
	cycle, i := n/l, n%l
	p := perm(cycle)
	if cycle > 0 && l > 1 && p[0] == perm(cycle - 1)[l-1] {
		p[0], p[1] = p[1], p[0]
	}
	return pool[p[i]]
}

// Season is the season being played. It's mixed into the boss order, so
// each season deals the pool afresh (Season 2, S12), and it labels the
// Season tab.
const Season = 3

const (
	ladderSalt = 0x51a0d1ad + Season
	raidSalt   = 0x7a1d + Season
)

// DefaultRoster is placeholder bosses. A real roster is loaded at start
// (see SetRoster) and kept out of the repository.
var DefaultRoster = Roster{
	Ladder: []BossDef{
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
	},
	Raid: []BossDef{
		{ID: "raid", Name: "Raid boss %d"}, {ID: "raid", Name: "Raid boss %d"},
		{ID: "raid", Name: "Raid boss %d"}, {ID: "raid", Name: "Raid boss %d"},
	},
}

var roster = DefaultRoster

// SetRoster replaces who the bosses are.
func SetRoster(r Roster) error {
	if len(r.Pool) == 0 && (len(r.Ladder) == 0 || len(r.Raid) == 0) {
		return fmt.Errorf("a roster needs a pool, or ladder and raid bosses")
	}
	for _, d := range append(append(append([]BossDef{}, r.Ladder...), r.Raid...), r.Pool...) {
		if d.ID == "" || d.Name == "" {
			return fmt.Errorf("every boss needs an id and a name")
		}
	}
	roster = r
	return nil
}

// Cast is every boss in the roster once, in roster order (the pool, or the
// ladder then the raid bosses), for the bestiary.
func Cast() []BossDef {
	var out []BossDef
	seen := map[string]bool{}
	for _, d := range append(append(append([]BossDef{}, roster.Pool...), roster.Ladder...), roster.Raid...) {
		if !seen[d.ID+"|"+d.Name] {
			seen[d.ID+"|"+d.Name] = true
			out = append(out, d)
		}
	}
	return out
}

// named is boss n's name: the roster's, numbered if it asks for it ("Boss
// %d"). A boss met again further round keeps its plain name (the user's
// choice, 11 Dec 2026: no "(round 2)").
func named(d BossDef, n int) string {
	if strings.Contains(d.Name, "%d") {
		return fmt.Sprintf(d.Name, n+1)
	}
	return d.Name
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
// counting at most TireTo hours (of chat time, R1), kept between RaidSizeMin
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
)

// NextRaidSize is how much bigger (or smaller) the next raid boss is than
// one that died age seconds old with done plain bosses' worth of damage
// taken off by players (1 for all of a plain boss; a Mecha killed outright
// is 2). A boss that only died because it tired shrinks (B4: one 5% done
// that fell over at 3 h 57 m used to grow x1.2).
func NextRaidSize(age int64, done float64) float64 {
	hours := math.Min(float64(max(age, 60))/3600, TireTo/3600)
	x := RaidOnTarget * math.Max(0, done) * RaidTargetHours / hours
	return math.Max(RaidSizeMin, math.Min(RaidSizeMax, x))
}

// Variant is a tougher form a boss can spawn as, with better drops.
type Variant string

const (
	Normal  Variant = ""
	Mega    Variant = "mega"
	Mecha   Variant = "mecha"
	Nuclear Variant = "nuclear"
	Void    Variant = "void"
)

// VariantInfo is a variant's odds and what it changes.
type VariantInfo struct {
	Variant Variant
	Prefix  string
	Chance  float64 // of a spawn
	HP      float64 // hit points multiplier
	Luck    float64 // extra drop luck
}

// Variants, rarest last.
var Variants = []VariantInfo{
	{Mega, "Mega", 0.15, 1.5, 0.15},
	{Mecha, "Mecha", 0.08, 2, 0.3},
	{Nuclear, "Nuclear", 0.05, 2.5, 0.5},
	{Void, "Void", 0.02, 3, 0.8},
}

func variantInfo(v Variant) (VariantInfo, bool) {
	for _, vi := range Variants {
		if vi.Variant == v {
			return vi, true
		}
	}
	return VariantInfo{}, false
}

// RollVariant picks how a new boss spawns: usually Normal.
func RollVariant(r RNG) Variant {
	u := r.Float64()
	for i := len(Variants) - 1; i >= 0; i-- { // rarest first
		if u < Variants[i].Chance {
			return Variants[i].Variant
		}
		u -= Variants[i].Chance
	}
	return Normal
}

// StrongEvery: every sixth raid boss spawns stronger than Mega, as Mecha,
// Nuclear or Void (16 Dec 2026, the user).
const StrongEvery = 6

// StrongRaid says whether raid boss n (from 0) is one of those.
func StrongRaid(n int) bool { return (n+1)%StrongEvery == 0 }

// RollStrongVariant picks Mecha, Nuclear or Void, by their usual odds against each other.
func RollStrongVariant(r RNG) Variant {
	var total float64
	for _, vi := range Variants {
		if vi.Variant != Mega {
			total += vi.Chance
		}
	}
	u := r.Float64() * total
	for i := len(Variants) - 1; i >= 0; i-- {
		if Variants[i].Variant == Mega {
			continue
		}
		if u < Variants[i].Chance {
			return Variants[i].Variant
		}
		u -= Variants[i].Chance
	}
	return Mecha
}

// With is the boss as a variant: more hit points, better drops, a new name.
func (b Boss) With(v Variant) Boss {
	vi, ok := variantInfo(v)
	if !ok {
		return b
	}
	b.Variant = v
	b.Name = vi.Prefix + "-" + b.Name
	b.HP = roundHP(float64(b.HP) * vi.HP)
	b.Luck = vi.Luck
	return b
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

// Rarity of an item: Wikidle's ten tiers, Junk to Ultimate, with its
// colours and its shape (each tier rarer than the last, the top 1.5% split
// four ways).
type Rarity int

const (
	Junk Rarity = iota
	Common
	Superior
	Heroic
	Fabled
	Eternal
	Mythic
	Ancient
	Legendary
	Ultimate
)

// Tier is a rarity's name and colour (Wikidle's, for dark backgrounds).
type Tier struct {
	Name  string
	Color string
}

// Tiers are the rarities in order.
var Tiers = []Tier{
	{"Junk", "#8a8f98"},
	{"Common", "#d8e4ff"},
	{"Superior", "#48c774"},
	{"Heroic", "#4c8dff"},
	{"Fabled", "#c66cff"},
	{"Eternal", "#f5b642"},
	{"Mythic", "#e65a5a"},
	{"Ancient", "#46c7c7"},
	{"Legendary", "#ff8c42"},
	{"Ultimate", "#ff5cc8"}, // pink since 11 Dec 2026 (was gold, too like Eternal); Wikidle too
}

// Announce is the rarity from which a drop is posted in Discord.
const Announce = Mythic

// Notable says whether a drop is rare enough to announce.
func (r Rarity) Notable() bool { return r >= Announce }

func (r Rarity) String() string {
	if r < Junk || r > Ultimate {
		return "Unknown"
	}
	return Tiers[r].Name
}

// Color is the rarity's colour as #rrggbb.
func (r Rarity) Color() string {
	if r < Junk || r > Ultimate {
		return "#8a8f98"
	}
	return Tiers[r].Color
}

// rarityOdds is the chance of each rarity or better, rarest first, at no
// luck: Ultimate 0.1%, Legendary 0.2%, Ancient 0.4%, Mythic 0.8%, Eternal
// 1.5%, Fabled 4%, Heroic 8%, Superior 15%, Common 25%, the rest Junk (45%),
// as Wikidle's bands.
var rarityOdds = []struct {
	r    Rarity
	odds float64
}{
	{Ultimate, 0.001},
	{Legendary, 0.003},
	{Ancient, 0.007},
	{Mythic, 0.015},
	{Eternal, 0.03},
	{Fabled, 0.07},
	{Heroic, 0.15},
	{Superior, 0.30},
	{Common, 0.55},
}

// RollRarity picks a rarity. luck (0..1) makes rarer ones likelier: at 1,
// every rarity's odds are 2.5 times better (Mythic or better 3.75%).
func RollRarity(r RNG, luck float64) Rarity { return RollRarityBoosted(r, luck, 1) }

// RollRarityBoosted is RollRarity with every rarer tier boost times likelier
// on top of luck (raid bosses, RaidRarityBoost).
func RollRarityBoosted(r RNG, luck, boost float64) Rarity {
	u := r.Float64() * rarityScale(luck, boost)
	for _, o := range rarityOdds {
		if u < o.odds {
			return o.r
		}
	}
	return Junk
}

// RarityChances is each rarity's chance (indexed by Rarity) of a roll with
// the given luck, matching RollRarity.
func RarityChances(luck float64) []float64 { return RarityChancesBoosted(luck, 1) }

// rarityScale is how much of the odds line a roll can land on: luck and a
// boost shrink it towards the rare end.
//
// Luck past 100% keeps counting at a gentler rate (16 Dec 2026, the user's
// pick from review 3): each further 25% makes every rarer tier OverLuckStep
// likelier, so a Trophy or a variant still helps on the late ladder.
func rarityScale(luck, boost float64) float64 {
	luck = math.Max(0, luck)
	s := 1 - 0.6*math.Min(1, luck)
	if luck > 1 {
		s /= 1 + OverLuckStep*(luck-1)/0.25
	}
	return s / math.Max(1, boost)
}

// OverLuckStep: see rarityScale.
const OverLuckStep = 0.10

// RarityChancesBoosted matches RollRarityBoosted.
func RarityChancesBoosted(luck, boost float64) []float64 {
	scale := rarityScale(luck, boost)
	out := make([]float64, Ultimate+1)
	below := 0.0
	for _, o := range rarityOdds {
		hi := math.Min(o.odds, scale)
		out[o.r] = math.Max(0, hi-below) / scale
		below = math.Max(below, hi)
	}
	out[Junk] = math.Max(0, scale-below) / scale
	return out
}
