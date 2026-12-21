package game

// The Melting Pot (Season 3, 20 Dec 2026, the user's design; it replaces the
// Forge). Power-ups (or, in the second pot, artefacts) from the bag go in for
// points by how rare they are; Melt empties the pot into the best chest its
// points reach. Anything short of the next chest is lost.

// PotTier is a chest the Melting Pot can make.
type PotTier struct {
	Points int    `json:"points"` // the least a pot needs
	Chest  string `json:"chest"`  // a Things id
	Key    string `json:"key,omitempty"`
	Name   string `json:"name"`
}

// PowerUpPot and ArtefactPot are the pots' chests, cheapest first. The
// cheapest is the ordinary chest with its key.
var (
	PowerUpPot = []PotTier{
		{20, "pupchest", "orangekey", "Power-up Chest"},
		{50, "pupchest2", "", "Rare Power-up Chest"},
		{120, "pupchest3", "", "Epic Power-up Chest"},
		{300, "pupchest4", "", "Legendary Power-up Chest"},
	}
	ArtefactPot = []PotTier{
		{20, "artchest", "redkey", "Artefact Chest"},
		{50, "artchest2", "", "Rare Artefact Chest"},
		{120, "artchest3", "", "Epic Artefact Chest"},
		{300, "artchest4", "", "Legendary Artefact Chest"},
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
