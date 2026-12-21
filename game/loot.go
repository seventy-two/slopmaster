package game

import (
	"math"
	"slices"
)

type weighted struct {
	id string
	w  int
}

func pick(r RNG, table []weighted) string {
	total := 0
	for _, t := range table {
		total += t.w
	}
	n := r.IntN(total)
	for _, t := range table {
		if n < t.w {
			return t.id
		}
		n -= t.w
	}
	return table[len(table)-1].id
}

// Weights were x4 on 15 Dec 2026 so the Megas could be a quarter of the
// rarest before them; everything else kept its odds against the rest.
var powerUpTable = []weighted{
	{"damage", 120}, {"poison", 60}, {"lucky", 60}, {"energy", 60},
	{"trophy", 24}, {"vorpal", 24}, {"damage5", 20}, {"poison5", 16}, {"superlucky", 16},
	{"poisonp", 8}, {"poisonpp", 4},
	{"vampire", 40},
	{"echop", 8}, {"superecho", 4}, {"padding", 4},
	// Crits (15 Dec 2026): Crit about as common as Poison; the Megas
	// extremely rare (the user's ask).
	{"crit", 60}, {"critdmg", 32}, {"supercrit", 4}, {"megacrit", 1}, {"megacritdmg", 1},
	{"megavorpal", 1},
	// Review 3 (16 Dec 2026, the user's picks).
	{"megaecho", 1}, {"secondwind", 16}, {"opener", 12}, {"thorns", 24}, {"megalucky", 1},
}

// RarePowerUp says whether a power-up is one of the rarest (weight 4 or
// less in powerUpTable: the Megas, Super Crit, Super Echo, Padding and
// the like). Bots put only these on the Exchange (19 Dec 2026).
func RarePowerUp(thing string) bool {
	for _, t := range powerUpTable {
		if t.id == thing {
			return t.w <= 4
		}
	}
	return false
}

// extraTable is a boss's extra drop, and a lucky find: power-ups mostly,
// then kits, keys and chests.
var extraTable = []weighted{
	{"powerup", 550},
	// Repair Kits halved from 150 (the Season 2 review, T11): Mythic and
	// better are never cursed, and 425 sat unused in bags. Season 3 (R8):
	// Repair Kits 75 -> 20 and Medkits 80 -> 30: 437 of 465 Repair Kits
	// dropped in Season 2 were still in bags, and more Medkits sat in bags
	// than had dropped, so being knocked out cost nothing.
	{"repair", 20}, {"upgrade", 50}, {"gold", 40}, {"medkit", 30},
	{"redkey", 50}, {"orangekey", 60}, {"crowbar", 40},
	{"artchest", 100}, {"pupchest", 60}, {"crate", 40},
	// Loose artefacts, about 1 extra in 30 (14 Dec 2026, the user's ask; Artefact
	// Chests doubled from 5 the same day).
	{"artefact", 40},
	// The Extractor (16 Dec 2026): weights x10 so it can be about as rare as a
	// Mega power-up in an extra (the user).
	{"extractor", 1},
}

// artefactTable is what an Artefact Chest or a loose artefact holds.
var artefactTable = []weighted{
	{"dd", 25}, {"td", 12}, {"qd", 5},
	{"charm", 12}, {"shield", 12}, {"booster", 12},
	{"venom", 8}, {"vedge", 5}, {"midas", 8}, {"echo", 6},
	{"focus", 8}, {"deadeye", 4}, // crits, 15 Dec 2026
	{"analyser", 4}, {"taunt", 8}, {"hourglass", 4}, {"scavenger", 8}, // review 3, 16 Dec 2026
}

// RollArtefact gives a random artefact.
func RollArtefact(r RNG) Item { return thing(pick(r, artefactTable)) }

// ArtefactOdds is the odds of each artefact when one drops.
func ArtefactOdds() []Odds { return oddsOf(artefactTable) }

func thing(id string) Item {
	return Item{Kind: Things[id].Kind, Thing: id}
}

// RollPowerUp gives a random power-up.
func RollPowerUp(r RNG) Item { return thing(pick(r, powerUpTable)) }

// CursedRepairBoost multiplies the Repair Kit's weight in extra drops while
// the player is wearing a cursed weapon: about 2% of extras normally, 7%
// when cursed.
const CursedRepairBoost = 4

// RollExtra gives a power-up, kit, key or chest. Without chests (a lucky find
// without Super Lucky), a chest roll becomes a power-up. A player stuck with
// a cursed weapon is likelier to get a Repair Kit.
func RollExtra(r RNG, chests, cursed bool) Item {
	table := extraTable
	if cursed {
		table = make([]weighted, len(extraTable))
		copy(table, extraTable)
		for i := range table {
			if table[i].id == "repair" {
				table[i].w *= CursedRepairBoost
			}
		}
	}
	id := pick(r, table)
	if id == "powerup" || (!chests && Things[id].Kind == KindChest) {
		return RollPowerUp(r)
	}
	if id == "artefact" {
		return RollArtefact(r)
	}
	return thing(id)
}

// Pet odds: killing your own boss, about 1 in 400 for its pet; a raid kill,
// 1 in 1,000 up to 1 in 200 for doing all the damage. A variant boss
// multiplies them by 1 + 2 x its luck (Void: x2.6).
const (
	PetLadderChance = 0.0025
	PetRaidChance   = 0.001
	PetRaidShare    = 0.004
)

// PetOf is the item for a boss's pet.
func PetOf(d *PetDef) Item {
	return Item{Kind: KindPet, Rarity: Ultimate, Thing: d.ID, Label: d.Name, Note: d.Blurb}
}

// rollPet gives the boss's pet with the given chance, boosted by its variant.
func rollPet(r RNG, boss Boss, chance float64) (Item, bool) {
	if boss.Pet == nil || r.Float64() >= chance*(1+2*boss.Luck) {
		return Item{}, false
	}
	return PetOf(boss.Pet), true
}

// Extra drop odds: a ladder kill always drops one extra, then another at
// LadderExtraMore, another at half that, and so on until a roll misses (16
// Dec 2026, the user; it was a single extra at 35%). A raid kill always
// drops RaidExtrasMin extras, plus one more at RaidThirdChance and another
// at RaidFourthChance, each up by its ...Luck times the drop's luck (15 Dec
// 2026, the user: raid bosses have far more HP, so 2-4 extras, by luck).
const (
	LadderExtraMore  = 0.5
	RaidExtrasMin    = 2
	RaidThirdChance  = 0.25
	RaidThirdLuck    = 0.5
	RaidFourthChance = 0.1
	RaidFourthLuck   = 0.4
)

// RaidRarityBoost makes every rarer tier of a raid weapon this many times
// likelier, on top of luck: at least Superior, Mythic or better 6% with no
// luck and 15% with full luck (15 Dec 2026, the user's ask).
const RaidRarityBoost = 4

// RaidExtras is how many extras a raid kill drops at the given luck.
func RaidExtras(r RNG, luck float64) int {
	luck = math.Max(0, math.Min(1, luck))
	n := RaidExtrasMin
	if r.Float64() < RaidThirdChance+RaidThirdLuck*luck {
		n++
	}
	if r.Float64() < RaidFourthChance+RaidFourthLuck*luck {
		n++
	}
	return n
}

// LadderLuck is the drop luck of killing ladder boss n (from 0): a tenth
// more each boss, full from the eleventh.
func LadderLuck(n int) float64 { return float64(n) / 10 }

// LadderLoot is what killing ladder boss n drops: a weapon, rarer further up
// the ladder (and with Trophy or a variant), often an extra, and very rarely
// the boss's pet.
func LadderLoot(r RNG, n int, trophy float64, boss Boss, cursed bool, extras int) []Item {
	drops := []Item{RollWeapon(r, RollRarity(r, LadderLuck(n)+trophy+boss.Luck), WeaponOptions{Tier: n + 1})}
	drops = append(drops, RollExtra(r, true, cursed))
	for p := LadderExtraMore; p > 0.001 && r.Float64() < p; p /= 2 {
		drops = append(drops, RollExtra(r, true, cursed))
	}
	for range extras { // Plunder, Scavenger
		drops = append(drops, RollExtra(r, true, cursed))
	}
	if pet, ok := rollPet(r, boss, PetLadderChance); ok {
		drops = append(drops, pet)
	}
	return drops
}

// RaidLoot is one player's drops from a raid kill, where share (0..1) is
// their part of the boss's damage: a bigger share, better luck. The weapon's
// tier is the ladder boss the player is on.
func RaidLoot(r RNG, share, trophy float64, boss Boss, cursed bool, tier int) []Item {
	luck := share + trophy + boss.Luck
	drops := []Item{RollWeapon(r, RollRarityBoosted(r, luck, RaidRarityBoost), WeaponOptions{Tier: tier})}
	for range RaidExtras(r, luck) {
		drops = append(drops, RollExtra(r, true, cursed))
	}
	if pet, ok := rollPet(r, boss, PetRaidChance+PetRaidShare*share); ok {
		drops = append(drops, pet)
	}
	return drops
}

// WelcomePack is what a Welcome Pack holds.
var WelcomePack = []string{
	"repair", "repair", "repair", "repair", "repair",
	"medkit", "medkit", "medkit", "medkit", "medkit",
	"artchest", "redkey", "pupchest", "orangekey", "crate", "crowbar",
}

// Odds is one outcome's chance, for the help page.
type Odds struct {
	ID string
	P  float64
}

func oddsOf(table []weighted) []Odds {
	total := 0
	for _, t := range table {
		total += t.w
	}
	out := make([]Odds, len(table))
	for i, t := range table {
		out[i] = Odds{t.id, float64(t.w) / float64(total)}
	}
	return out
}

// ExtraOdds is the extra-drop table's odds ("powerup" is a random power-up,
// see PowerUpOdds), with Repair Kits boosted when cursed.
func ExtraOdds(cursed bool) []Odds {
	table := extraTable
	if cursed {
		table = slices.Clone(extraTable)
		for i := range table {
			if table[i].id == "repair" {
				table[i].w *= CursedRepairBoost
			}
		}
	}
	return oddsOf(table)
}

// PowerUpOdds is the odds of each power-up when one drops.
func PowerUpOdds() []Odds { return oddsOf(powerUpTable) }

// RareArtefact says whether an artefact is one of the rare ones (weight 5 or
// less: Quad Damage, Vorpal Edge, Deadeye, Analyser, Hourglass).
func RareArtefact(thing string) bool {
	for _, t := range artefactTable {
		if t.id == thing {
			return t.w <= 5
		}
	}
	return false
}
