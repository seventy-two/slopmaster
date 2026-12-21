package game

import "math"

// A Weapons Crate's weapon (Season 2, S9) rolls with the opener's ladder
// luck plus Trophy (at least CrateLuck, a boss 11 kill's), and every rarer
// tier CrateBoost times likelier on top. (Season 1 crates were fixed at
// CrateLuck, so past boss 11 a kill dropped better than a crate.)
const (
	CrateLuck  = 1
	CrateBoost = 2
)

// TieredCrates are the shop's crates that promise a rarity: the weapon rolls
// like a Weapons Crate's, and comes out at least that rare.
var TieredCrates = map[string]Rarity{"crate7": Ancient, "crate8": Legendary, "crate9": Ultimate}

// RichChests flatten the power-up or artefact odds: each thing's weight is
// raised to this power, so rare things gain the most (Rare 0.5: a Mega
// power-up 0.8% -> 4.7% a roll; Epic 0.25: 10%).
var RichChests = map[string]float64{"pupchest2": 0.5, "pupchest3": 0.25, "pupchest4": 0.1, "artchest2": 0.5, "artchest3": 0.25, "artchest4": 0.05}

// pickFlat picks from a table with each weight raised to exp.
func pickFlat(r RNG, table []weighted, exp float64) string {
	total := 0.0
	for _, t := range table {
		total += math.Pow(float64(t.w), exp)
	}
	u := r.Float64() * total
	for _, t := range table {
		w := math.Pow(float64(t.w), exp)
		if u < w {
			return t.id
		}
		u -= w
	}
	return table[len(table)-1].id
}

// FlatOdds is a table's odds with each weight raised to exp, for help.
func FlatOdds(powerUps bool, exp float64) []Odds {
	table := artefactTable
	if powerUps {
		table = powerUpTable
	}
	total := 0.0
	for _, t := range table {
		total += math.Pow(float64(t.w), exp)
	}
	out := make([]Odds, len(table))
	for i, t := range table {
		out[i] = Odds{t.id, math.Pow(float64(t.w), exp) / total}
	}
	return out
}

// OpenChest rolls what a chest holds. A crate's weapon is of the tier given
// (the ladder boss the player is on), rolled with the opener's luck.
func OpenChest(r RNG, chest string, tier int, luck float64) []Item {
	switch chest {
	case "artchest":
		return []Item{RollArtefact(r)}
	case "pupchest":
		return []Item{RollPowerUp(r), RollPowerUp(r), RollPowerUp(r)}
	case "crate":
		rarity := RollRarityBoosted(r, math.Max(CrateLuck, luck), CrateBoost)
		return []Item{RollWeapon(r, rarity, WeaponOptions{NoCurse: true, Identified: true, Tier: tier})}
	case "crate7", "crate8", "crate9":
		rarity := max(TieredCrates[chest], RollRarityBoosted(r, math.Max(CrateLuck, luck), CrateBoost))
		return []Item{RollWeapon(r, rarity, WeaponOptions{NoCurse: true, Identified: true, Tier: tier})}
	case "pupchest2", "pupchest3", "pupchest4":
		e := RichChests[chest]
		return []Item{thing(pickFlat(r, powerUpTable, e)), thing(pickFlat(r, powerUpTable, e)), thing(pickFlat(r, powerUpTable, e))}
	case "artchest2", "artchest3", "artchest4":
		return []Item{thing(pickFlat(r, artefactTable, RichChests[chest]))}
	case "welcome":
		var out []Item
		for _, id := range WelcomePack {
			out = append(out, thing(id))
		}
		return out
	}
	return nil
}
