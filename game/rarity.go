package game

import "math"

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
