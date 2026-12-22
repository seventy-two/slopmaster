package game

import (
	"fmt"
	"math"
	"slices"
)

// Attr is a magic weapon's attribute: what its level applies to.
type Attr string

const (
	AttrNone Attr = "" // the level is damage: +20% a level
	// AttrEnergy: the adrenaline bar holds EnergyBarPerLevel% more and +0.5%
	// chance a message to find an artefact, a level. Every attribute's level
	// is damage too, like a plain weapon's (15 Dec 2026, the user).
	AttrEnergy Attr = "energy"
	AttrLucky  Attr = "lucky"  // +0.5% chance a message to find something, a level
	AttrPoison Attr = "poison" // 5% of each hit again as poison, a level
	// Added 9 Dec 2026 with boss attacks: lifesteal, 3% a level (see game.Heal).
	AttrVampire Attr = "vampire"
	// AttrKeen: +2% crit chance a level (15 Dec 2026, with the crit set).
	AttrKeen Attr = "keen"
)

// Weapon is a magic weapon. Its level and attribute are hidden until it's
// identified (first worn).
type Weapon struct {
	Gun        string   `json:"gun"`
	Level      int      `json:"level"`
	Attr       Attr     `json:"attr,omitempty"`
	Power      bool     `json:"power,omitempty"` // a Weapon of Power
	Slots      int      `json:"slots,omitempty"` // power-up slots (Weapons of Power)
	PowerUps   []string `json:"powerups,omitempty"`
	Uniques    []string `json:"uniques,omitempty"` // Mythic and better: see Uniques
	Identified bool     `json:"identified,omitempty"`
	// Tier is the number of the ladder boss it dropped from (raid drops and
	// crates: the boss the player was on). 0 is a weapon from before tiers,
	// which counts as tier 1. Hidden from players.
	Tier int `json:"tier,omitempty"`
}

// Weapon tiers: x1.35 damage a tier past 6 from 11 Dec 2026, dropped for
// player level on 15 Dec, then back the same day at TierStep a tier (the
// user: slow enough that rarity still matters, e.g. a tier 20 Eternal about
// matches a tier 10 Legendary, never a tier 11 Junk beating a tier 10
// Ultimate), and hidden on the page.
const TierStep = 1.035

// TierMult is a weapon tier's damage multiplier.
func TierMult(tier int) float64 {
	return math.Pow(TierStep, float64(max(0, tier-1)))
}

// DamagePerLevel is the +% damage of each level of a plain weapon (doubled
// from 10 on 11 Dec 2026, so an Ultimate +10 triples damage). Cursed levels
// stay at CursePerLevel.
const (
	DamagePerLevel = 20
	CursePerLevel  = 10
)

// levelDamage is the +% damage of a plain weapon's level.
func levelDamage(level int) int {
	if level < 0 {
		return CursePerLevel * level
	}
	return DamagePerLevel * level
}

// Unique is a special effect only Mythic and better weapons roll.
type Unique struct {
	Name string
	Desc string
}

// Uniques are the special effects: Mythic and Ancient weapons roll one,
// Legendary two, Ultimate three (UniqueCount).
var Uniques = map[string]Unique{
	"doubletap":   {"Double Tap", "a message has a 10% chance to hit twice"},
	"executioner": {"Executioner", "+50% damage to a boss under 25% HP"},
	"weakspot":    {"Weakspot", "weaknesses are tripled instead of doubled"},
	"thunder":     {"Thunderclap", "5% chance a message also deals 3% of the raid boss's HP"},
	"plunder":     {"Plunder", "your own boss kills drop an extra item"},
	"midas":       {"Midas", "your own boss kills pay slopcoin, 10 times the boss's number"},
	// Crits, 15 Dec 2026.
	"overkill":  {"Overkill", "crits do triple damage instead of double"},
	"chaincrit": {"Chain Crit", "a crit has a 50% chance to crit again (up to 3 times)"},
	"critecho":  {"Critical Echo", "every crit also echoes for 100% of the hit"},
	// 16 Dec 2026, from review 3 (the user's picks).
	"opportunist": {"Opportunist", "bosses' resistances don't apply to you"},
	"aftershock":  {"Aftershock", "a message that kills your own boss hits the raid boss a second time"},
}

// UniqueCount is how many unique effects a weapon of a rarity rolls.
func UniqueCount(r Rarity) int {
	switch {
	case r == Ultimate:
		return 3
	case r == Legendary:
		return 2
	case r >= Mythic:
		return 1
	}
	return 0
}

// uniqueOrder fixes the order uniques are drawn in, so rolls are repeatable.
var uniqueOrder = []string{"doubletap", "executioner", "weakspot", "thunder", "plunder", "midas", "overkill", "chaincrit", "critecho", "opportunist", "aftershock"}

// UniqueOrder is every unique, in roll order (for the Help tab).
func UniqueOrder() []string { return append([]string(nil), uniqueOrder...) }

// Unique effects' numbers.
const (
	DoubleTapChance   = 0.10
	ExecuteBelow      = 0.25 // of the boss's HP
	ExecutePct        = 50
	ThunderChance     = 0.05
	ThunderPct        = 3 // of the raid boss's HP
	MidasCoinsPerBoss = 10
)

// Cursed says whether the weapon is cursed: a negative level. A cursed
// weapon can't be taken off until it's repaired.
func (w *Weapon) Cursed() bool { return w != nil && w.Level < 0 }

// DPC is the damage per character of chat a player of the given level
// does with the weapon, before crits, weaknesses and artefacts: the
// weapon's level (plain weapons), Damage power-ups and tier, times the
// player's level multiplier and their Slop Grid's, if it's given.
func (w *Weapon) DPC(level int, g ...Grid) float64 {
	lo := LoadoutOf(w)
	if len(g) > 0 {
		lo = lo.WithGrid(g[0])
	}
	return lo.GunMult() * lo.TierMult * LevelMult(level)
}

// Count is how many of a power-up are slotted in.
func (w *Weapon) Count(id string) int {
	n := 0
	for _, p := range w.PowerUps {
		if p == id {
			n++
		}
	}
	return n
}

// CanSlot says whether a power-up fits the weapon, and if not, why not.
func CanSlot(w *Weapon, powerUp string) (bool, string) { return CanSlotWith(w, powerUp, 0) }

// CanSlotWith is CanSlot with extra slots on top of the weapon's own.
func CanSlotWith(w *Weapon, powerUp string, extra int) (bool, string) {
	t, ok := Things[powerUp]
	switch {
	case !ok || t.Kind != KindPowerUp:
		return false, "That isn't a power-up."
	case w == nil:
		return false, "Wear a Weapon of Power to slot power-ups in."
	case !w.Power:
		return false, "Only a Weapon of Power has power-up slots."
	case len(w.PowerUps) >= w.Slots+extra:
		return false, "Your weapon's slots are all full."
	case w.Count(powerUp) >= t.Cap:
		return false, fmt.Sprintf("Your weapon already has as many %s as it can take.", t.Name)
	}
	return true, ""
}

// Guns are the weapon types (cosmetic for now).
var Guns = []string{"Shotgun", "Minigun", "Grenade Launcher", "Rocket Launcher", "Sniper Rifle",
	"Link Gun", "Plasma Rifle", "Flak Cannon", "Enforcer", "Shock Rifle",
	// Added 9 Dec 2026 with the user's redrawn gun sheet.
	"Redeemer", "Railgun", "Pulse Gun", "Bio Rifle", "Lightning Gun", "Assault Rifle"}

// GunRenames are the user's renames of 14 Dec 2026, old name to new: each
// sprite kept its picture and took the new name (store.go migration 11).
var GunRenames = [][2]string{
	{"Flak Cannon", "Grenade Launcher"}, {"Lightning Gun", "Link Gun"},
	{"Grenade Launcher", "Flak Cannon"}, {"Railgun", "Shock Rifle"},
	{"Ion Cannon", "Redeemer"}, {"Pulse Rifle", "Railgun"},
	{"Heavy Repeater", "Pulse Gun"}, {"Coil Pistol", "Bio Rifle"},
	{"Bio Gun", "Lightning Gun"}, {"Bullpup", "Assault Rifle"},
	{"Assault Rifle", "Enforcer"},
}

// AttrOdds is how a weapon with a positive level gets an attribute: one
// roll, the first band it falls under (so Energy 15%, Lucky 15%, Poison
// 15%, Vampiric 12%, Keen 12%, and the rest, 31%, plain damage).
var AttrOdds = []struct {
	Attr  Attr
	Below float64
}{{AttrEnergy, 0.15}, {AttrLucky, 0.30}, {AttrPoison, 0.45}, {AttrVampire, 0.57}, {AttrKeen, 0.69}}

// CursedChance is a rarity's chance that its weapon is cursed.
func CursedChance(r Rarity) float64 { return cursedChance[r] }

// LevelRange is a rarity's level range when not cursed.
func LevelRange(r Rarity) (lo, hi int) { return levels[r][0], levels[r][1] }

// cursedChance is each rarity's chance that a weapon is cursed.
var cursedChance = []float64{0.5, 0.15, 0.15, 0.10, 0.08, 0.05, 0, 0, 0, 0}

// levels is each rarity's level range when not cursed.
var levels = [][2]int{{0, 0}, {0, 2}, {1, 2}, {2, 3}, {3, 4}, {4, 5}, {5, 6}, {6, 7}, {8, 9}, {10, 10}}

// Junk is a scratch card: half are cursed, but of the rest one in five is a
// hidden +2 to +4 (10% of all Junk), the others a plain +0.
const (
	JunkJackpot = 0.2
	JunkJackMin = 2
	JunkJackMax = 4
)

// WeaponOptions change a weapon roll.
type WeaponOptions struct {
	NoCurse    bool // weapons crates never hold cursed weapons
	Identified bool
	Tier       int // see Weapon.Tier
}

// GoldRetuneTiers is how many tiers a Gold Upgrade Kit adds to a Weapon of
// Power, never past the boss its wearer is on (the Season 2 review, M4:
// Gold Kits had no use once you wore a Mythic or better, and guns went
// stale with their power-ups locked in).
const GoldRetuneTiers = 10

// Retune is the tier a Gold Upgrade Kit takes a weapon of tier to, for a
// wearer on ladder boss boss (from 1): no higher than that boss, and never
// lower than it was.
func Retune(tier, boss int) int {
	tier = max(1, tier)
	return max(tier, min(tier+GoldRetuneTiers, boss))
}

// RetuneGain is how much harder, in percent, a weapon hits after a Gold
// Upgrade Kit takes it from one tier to another.
func RetuneGain(from, to int) int {
	return int(math.Round(100 * (TierMult(to)/TierMult(from) - 1)))
}

// MaxSlots is the most power-up slots a weapon can have; Upgrade Kits stop
// there (the user's cap, 11 Dec 2026). A new Ultimate has 15.
const MaxSlots = 20

// RollWeapon makes a weapon of the given rarity. Mythic and better are
// always Weapons of Power, with 5 slots plus one a level.
func RollWeapon(r RNG, rarity Rarity, o WeaponOptions) Item {
	w := &Weapon{Gun: Guns[r.IntN(len(Guns))], Identified: o.Identified, Tier: o.Tier}
	if !o.NoCurse && r.Float64() < cursedChance[rarity] {
		w.Level = -1 - r.IntN(3)
	} else {
		lv := levels[rarity]
		if rarity == Junk && r.Float64() < JunkJackpot {
			lv = [2]int{JunkJackMin, JunkJackMax}
		}
		w.Level = lv[0] + r.IntN(lv[1]-lv[0]+1)
		if w.Level > 0 {
			u := r.Float64()
			for _, a := range AttrOdds {
				if u < a.Below {
					w.Attr = a.Attr
					break
				}
			}
		}
	}
	if rarity >= Mythic {
		w.Power = true
		w.Slots = 5 + w.Level
		for n := UniqueCount(rarity); len(w.Uniques) < n; {
			u := uniqueOrder[r.IntN(len(uniqueOrder))]
			if !slices.Contains(w.Uniques, u) {
				w.Uniques = append(w.Uniques, u)
			}
		}
	}
	return Item{Kind: KindWeapon, Rarity: rarity, Weapon: w}
}
