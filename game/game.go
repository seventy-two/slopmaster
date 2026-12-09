// Package game holds Slopmaster's rules: how much damage a chat message does,
// the bosses' hit points, and the loot they drop. It is pure: no I/O, and all
// randomness comes from the caller's RNG, so a message always rolls the same.
package game

import (
	"fmt"
	"math"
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
const (
	ShortMax = 60  // a message under this many characters is short
	LongMin  = 200 // a message of at least this many characters is long
)

// IsShort says whether the message counts as short.
func (m Msg) IsShort() bool { return m.Chars < ShortMax }

// IsLong says whether the message counts as long.
func (m Msg) IsLong() bool { return m.Chars >= LongMin }

// Weakness is what a boss takes double damage from.
type Weakness string

const (
	WeakNone    Weakness = ""
	WeakReplies Weakness = "replies"
	WeakShort   Weakness = "short"
	WeakLong    Weakness = "long"
)

// Describe is the weakness in words for the page.
func (w Weakness) Describe() string {
	switch w {
	case WeakReplies:
		return "Weak to replies"
	case WeakShort:
		return fmt.Sprintf("Weak to messages under %d characters", ShortMax)
	case WeakLong:
		return fmt.Sprintf("Weak to messages of %d+ characters", LongMin)
	}
	return ""
}

// Matches says whether the message hits the weakness.
func (w Weakness) Matches(m Msg) bool {
	switch w {
	case WeakReplies:
		return m.Reply
	case WeakShort:
		return m.IsShort()
	case WeakLong:
		return m.IsLong()
	}
	return false
}

// Crits: every hit has BaseCrit % chance to do BaseCritDamage % damage.
const (
	BaseCrit       = 5
	BaseCritDamage = 200
)

// Damage is what a message does to a boss with weakness weak, given the
// equipped gear. critRoll (0..1) decides a crit, so the raid and ladder hits
// of one message crit together.
func Damage(m Msg, gear []Item, weak Weakness, critRoll float64) (dmg int64, crit bool) {
	if m.Chars <= 0 {
		return 0, false
	}
	pct, critChance, critDamage := 100, BaseCrit, BaseCritDamage
	for _, it := range gear {
		for _, a := range it.Affixes {
			switch a.Kind {
			case AffixPower:
				pct += a.Value
			case AffixReplies:
				if m.Reply {
					pct += a.Value
				}
			case AffixShort:
				if m.IsShort() {
					pct += a.Value
				}
			case AffixLong:
				if m.IsLong() {
					pct += a.Value
				}
			case AffixCritChance:
				critChance += a.Value
			case AffixCritDamage:
				critDamage += a.Value
			}
		}
	}
	d := float64(m.Chars) * float64(pct) / 100
	if weak.Matches(m) {
		d *= 2
	}
	if critRoll*100 < float64(critChance) {
		crit = true
		d = d * float64(critDamage) / 100
	}
	dmg = int64(math.Round(d))
	if dmg < 1 {
		dmg = 1
	}
	return dmg, crit
}

// Boss is one boss: placeholders until there are real designs.
type Boss struct {
	Name string   `json:"name"`
	HP   int64    `json:"hp"`
	Weak Weakness `json:"weak"`
}

// LadderBosses is each player's own ladder. Bosses past the end of the table
// carry on the curve (see Ladder). Tuned against #idiots: the server writes
// about 3,200 characters a day and its busiest member about 1,400, so an
// active chatter clears the first three in a day and the tenth takes weeks.
var LadderBosses = []Boss{
	{"Boss 1", 300, WeakNone},
	{"Boss 2", 550, WeakShort},
	{"Boss 3", 1000, WeakReplies},
	{"Boss 4", 1800, WeakLong},
	{"Boss 5", 3200, WeakNone},
	{"Boss 6", 5800, WeakShort},
	{"Boss 7", 10500, WeakReplies},
	{"Boss 8", 19000, WeakLong},
	{"Boss 9", 34000, WeakShort},
	{"Boss 10", 60000, WeakReplies},
}

var weakCycle = []Weakness{WeakNone, WeakShort, WeakReplies, WeakLong}

// Ladder is ladder boss n (from 0).
func Ladder(n int) Boss {
	if n < len(LadderBosses) {
		return LadderBosses[n]
	}
	last := LadderBosses[len(LadderBosses)-1]
	extra := n - len(LadderBosses) + 1
	return Boss{
		Name: fmt.Sprintf("Boss %d", n+1),
		HP:   roundHP(float64(last.HP) * math.Pow(1.6, float64(extra))),
		Weak: weakCycle[n%len(weakCycle)],
	}
}

// RaidBaseHP is the first raid boss: about a day of the server's chat.
const RaidBaseHP = 3000

// Raid is raid boss n (from 0), shared by the whole channel.
func Raid(n int) Boss {
	return Boss{
		Name: fmt.Sprintf("Raid boss %d", n+1),
		HP:   roundHP(RaidBaseHP * math.Pow(1.4, float64(n))),
		Weak: weakCycle[(n+2)%len(weakCycle)],
	}
}

// roundHP keeps two significant figures, so hit points read cleanly.
func roundHP(hp float64) int64 {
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
	{"Ultimate", "#ffdf4d"},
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

// Slot is where an item is worn.
type Slot string

const (
	Weapon  Slot = "weapon"
	Armour  Slot = "armour"
	Trinket Slot = "trinket"
	Pet     Slot = "pet"
)

// Slots in display order.
var Slots = []Slot{Weapon, Armour, Trinket, Pet}

// AffixKind is what an affix does. Values are percentage points.
type AffixKind string

const (
	AffixPower      AffixKind = "power"       // +% damage
	AffixCritChance AffixKind = "crit_chance" // +% crit chance
	AffixCritDamage AffixKind = "crit_damage" // +% crit damage
	AffixReplies    AffixKind = "replies"     // +% damage with replies
	AffixShort      AffixKind = "short"       // +% damage with short messages
	AffixLong       AffixKind = "long"        // +% damage with long messages
)

// Affix is one bonus on an item.
type Affix struct {
	Kind  AffixKind `json:"kind"`
	Value int       `json:"value"`
}

// Describe is the affix in words, e.g. "+12% damage with replies".
func (a Affix) Describe() string {
	switch a.Kind {
	case AffixPower:
		return fmt.Sprintf("+%d%% damage", a.Value)
	case AffixCritChance:
		return fmt.Sprintf("+%d%% crit chance", a.Value)
	case AffixCritDamage:
		return fmt.Sprintf("+%d%% crit damage", a.Value)
	case AffixReplies:
		return fmt.Sprintf("+%d%% damage with replies", a.Value)
	case AffixShort:
		return fmt.Sprintf("+%d%% damage with short messages", a.Value)
	case AffixLong:
		return fmt.Sprintf("+%d%% damage with long messages", a.Value)
	}
	return string(a.Kind)
}

// affixRanges is each kind's value range at Junk; higher rarities
// multiply it by (rarity + 1).
var affixRanges = []struct {
	kind     AffixKind
	min, max int
}{
	{AffixPower, 2, 4},
	{AffixCritChance, 1, 2},
	{AffixCritDamage, 8, 15},
	{AffixReplies, 4, 8},
	{AffixShort, 4, 8},
	{AffixLong, 4, 8},
}

// affixCount is how many affixes an item of each rarity has.
var affixCount = []int{1, 1, 1, 2, 2, 2, 3, 3, 3, 4}

// Item is a piece of loot. ID is set by the store.
type Item struct {
	ID      int64   `json:"id"`
	Slot    Slot    `json:"slot"`
	Rarity  Rarity  `json:"rarity"`
	Name    string  `json:"name"`
	Affixes []Affix `json:"affixes"`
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
func RollRarity(r RNG, luck float64) Rarity {
	luck = math.Max(0, math.Min(1, luck))
	u := r.Float64() * (1 - 0.6*luck)
	for _, o := range rarityOdds {
		if u < o.odds {
			return o.r
		}
	}
	return Junk
}

// RollItem makes a weapon, armour or trinket of the given rarity, with
// distinct affixes.
func RollItem(r RNG, rarity Rarity) Item {
	gear := []Slot{Weapon, Armour, Trinket}
	slot := gear[r.IntN(len(gear))]
	it := Item{Slot: slot, Rarity: rarity, Name: placeholderName(rarity, slot)}
	used := map[AffixKind]bool{}
	for len(it.Affixes) < affixCount[rarity] {
		ar := affixRanges[r.IntN(len(affixRanges))]
		if used[ar.kind] {
			continue
		}
		used[ar.kind] = true
		v := (ar.min + r.IntN(ar.max-ar.min+1)) * (int(rarity) + 1)
		it.Affixes = append(it.Affixes, Affix{Kind: ar.kind, Value: v})
	}
	return it
}

// RollPet gives a pet with the given chance (0..1). Pets are cosmetic.
func RollPet(r RNG, chance float64) (Item, bool) {
	if r.Float64() >= chance {
		return Item{}, false
	}
	rarity := RollRarity(r, 0.5)
	return Item{Slot: Pet, Rarity: rarity, Name: placeholderName(rarity, Pet)}, true
}

// placeholderName is e.g. "Mythic weapon" until items have real names.
func placeholderName(r Rarity, s Slot) string {
	return r.String() + " " + strings.ToLower(string(s))
}

// LadderLoot is what killing ladder boss n drops: one item, rarer further up
// the ladder, and sometimes a pet.
func LadderLoot(r RNG, n int) []Item {
	drops := []Item{RollItem(r, RollRarity(r, float64(n)/10))}
	if pet, ok := RollPet(r, 0.02); ok {
		drops = append(drops, pet)
	}
	return drops
}

// RaidLoot is one player's drops from a raid kill, where share (0..1) is
// their part of the boss's damage: a bigger share, better luck.
func RaidLoot(r RNG, share float64) []Item {
	drops := []Item{RollItem(r, RollRarity(r, share))}
	if pet, ok := RollPet(r, 0.01+0.04*share); ok {
		drops = append(drops, pet)
	}
	return drops
}
