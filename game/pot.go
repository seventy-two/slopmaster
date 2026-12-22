package game

// The Melting Pot (Season 3, 20 Dec 2026, the user's design; it replaces the
// Forge). Power-ups (or, in the second pot, artefacts) from the bag go in for
// points by how rare they are; Melt empties the pot into the best chest its
// points reach. Anything short of the next chest is lost. There's a
// third pot for weapons (22 Dec 2026, the user), which makes three crates a
// melt; the guns in those can't go back in (Item.NoPot).

// PotMakes is how many chests (and keys) one melt of a pot makes.
func PotMakes(kind Kind) int {
	if kind == KindWeapon {
		return 3
	}
	return 1
}

// PotTier is a chest the Melting Pot can make.
type PotTier struct {
	Points int    `json:"points"` // the least a pot needs
	Chest  string `json:"chest"`  // a Things id
	Key    string `json:"key,omitempty"`
	Name   string `json:"name"`
}

// PowerUpPot, ArtefactPot and WeaponPot are the pots' chests, cheapest first. The
// cheapest is the ordinary chest with its key.
var (
	PowerUpPot = []PotTier{
		{20, "pupchest", "orangekey", "Power-up Chest"},
		{50, "pupchest2", "", "Rare Power-up Chest"},
		{120, "pupchest3", "", "Epic Power-up Chest"},
		{300, "pupchest4", "", "Legendary Power-up Chest"},
	}
	// 40, not 20, for the first: a chest's artefact is worth 29 points on
	// average, so at 20 the pot fed itself.
	ArtefactPot = []PotTier{
		{40, "artchest", "redkey", "Artefact Chest"},
		{50, "artchest2", "", "Rare Artefact Chest"},
		{120, "artchest3", "", "Epic Artefact Chest"},
		{300, "artchest4", "", "Legendary Artefact Chest"},
	}
	WeaponPot = []PotTier{
		{50, "crate", "crowbar", "Weapons Crate"},
		{200, "crate7", "", "Ancient Crate"},
		{500, "crate8", "", "Legendary Crate"},
		{2500, "crate9", "", "Ultimate Crate"},
	}
)

// PotPoints is what a power-up or artefact is worth in the Melting Pot, by
// its weight in the drop table: power-ups 1 (common), 3, 8, 25, 100 (the
// Megas); artefacts 10, 25, 60 (they drop far less often). 0: not potable.
func PotPoints(id string) int {
	for _, t := range powerUpTable {
		if t.id == id {
			switch {
			case t.w >= 40:
				return 1
			case t.w >= 16:
				return 3
			case t.w >= 8:
				return 8
			case t.w >= 2:
				return 25
			default:
				return 100
			}
		}
	}
	for _, t := range artefactTable {
		if t.id == id {
			switch {
			case t.w >= 20:
				return 10
			case t.w >= 8:
				return 25
			default:
				return 60
			}
		}
	}
	return 0
}

// weaponPot is a weapon's points by rarity: about a tenth of its slopcoin.
var weaponPot = []int{1, 1, 2, 3, 5, 10, 20, 50, 100, 500}

// WeaponPotPoints is what a weapon of a rarity is worth in the Weapon Pot.
func WeaponPotPoints(r Rarity) int {
	if r < Junk || r > Ultimate {
		return 1
	}
	return weaponPot[r]
}

// PotPointsOf is what an item is worth in its pot; 0 if it can't go in.
func PotPointsOf(it Item) int {
	switch {
	case it.Kind == KindWeapon && it.NoPot:
		return 0
	case it.Kind == KindWeapon:
		return WeaponPotPoints(it.Rarity)
	case it.Kind == KindPowerUp, it.Kind == KindArtefact:
		return PotPoints(it.Thing)
	}
	return 0
}

// PotTierFor is the best chest a pot of points makes, or false below the
// cheapest.
func PotTierFor(tiers []PotTier, points int) (PotTier, bool) {
	var best PotTier
	ok := false
	for _, t := range tiers {
		if points >= t.Points {
			best, ok = t, true
		}
	}
	return best, ok
}
