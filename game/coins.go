package game

// rarityCoins is what a weapon of each rarity sells for: Wikidle's coins
// per tier.
var rarityCoins = []int64{1, 10, 20, 35, 50, 100, 200, 500, 1000, 5000}

// thingCoins is what a power-up, kit, key, chest or artefact sells for.
var thingCoins = map[string]int64{
	"damage": 15, "poison": 15, "lucky": 15, "energy": 15,
	"trophy": 40, "vampire": 20, "damage5": 60, "poison5": 60, "superlucky": 60, "vorpal": 60,
	"poisonp": 120, "poisonpp": 250, "echop": 120, "superecho": 250, "padding": 250,
	"crit": 15, "critdmg": 25, "supercrit": 250, "megacrit": 1000, "megacritdmg": 1000, "megavorpal": 1000,
	"repair": 25, "upgrade": 40, "gold": 100, "medkit": 20,
	"redkey": 20, "orangekey": 20, "crowbar": 20,
	"artchest": 30, "pupchest": 30, "crate": 30, "welcome": 50,
	"crate7": 500, "crate8": 1000, "crate9": 5000,
	"pupchest2": 100, "pupchest3": 250, "artchest2": 100, "artchest3": 250,
	"pupchest4": 500, "artchest4": 500,
	"dd": 50, "td": 100, "qd": 150,
	"charm": 40, "shield": 40, "booster": 30, "venom": 60, "vedge": 100, "midas": 50, "echo": 60,
	"focus": 50, "deadeye": 150,
	"megaecho": 1000, "secondwind": 60, "opener": 60, "thorns": 40, "megalucky": 1000,
	"analyser": 100, "taunt": 40, "hourglass": 80, "scavenger": 40, "extractor": 500,
}

// PowerUpCoins is what each power-up slotted into a weapon adds to its price.
const PowerUpCoins = 10

// UnknownSellShare is the share of its price an unidentified weapon sells for
// (18 Dec 2026, the user: a quarter off): try it on first for the full price.
const UnknownSellShare = 0.75

// SellValue is what an item sells for in slopcoin, or 0 if it can't be sold
// (pets are keepsakes).
func SellValue(it Item) int64 {
	switch it.Kind {
	case KindWeapon:
		if it.Rarity < Junk || it.Rarity > Ultimate {
			return 1
		}
		v := rarityCoins[it.Rarity]
		if it.Weapon != nil {
			v += PowerUpCoins * int64(len(it.Weapon.PowerUps))
			if !it.Weapon.Identified {
				v = max(1, int64(float64(v)*UnknownSellShare))
			}
		}
		return v
	case KindPet:
		return 0
	}
	return thingCoins[it.Thing]
}

// ThingCoins is what a power-up, kit, key, chest or artefact sells for.
func ThingCoins(id string) int64 { return thingCoins[id] }

// RarityCoins is what a weapon of a rarity sells for (plus PowerUpCoins
// for each slotted power-up).
func RarityCoins(r Rarity) int64 { return rarityCoins[r] }
