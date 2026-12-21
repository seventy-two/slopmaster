package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNames(t *testing.T) {
	w := Item{Kind: KindWeapon, Rarity: Fabled, Weapon: &Weapon{Gun: "Minigun", Level: 3, Attr: AttrLucky}}
	assert.Equal(t, "Fabled Minigun", w.Name())
	assert.Contains(t, w.Lines()[0], "Unidentified")
	w.Weapon.Identified = true
	assert.Equal(t, "Lucky Minigun +3", w.Name())
	assert.Equal(t, []string{"+60% damage", "+1.5% chance a message to find something"}, w.Lines()[:2])

	c := Item{Kind: KindWeapon, Weapon: &Weapon{Gun: "Flak Cannon", Level: -2, Identified: true}}
	assert.Equal(t, "Flak Cannon -2", c.Name())
	assert.Equal(t, []string{"-20% damage", "Cursed: stuck in your hand until you use a Repair Kit"}, c.Lines())

	p := Item{Kind: KindWeapon, Rarity: Mythic, Weapon: &Weapon{Gun: "Railgun", Level: 5, Power: true, Slots: 10, PowerUps: []string{"damage"}, Identified: true}}
	assert.Equal(t, "Railgun of Power +5", p.Name())
	assert.Contains(t, p.Lines(), "Power-up slots: 1 of 10 used")
	assert.True(t, p.Notable())

	assert.Equal(t, "Red Key", Item{Kind: KindKey, Thing: "redkey"}.Name())
	assert.Equal(t, "Legendary pet", Item{Kind: KindPet, Rarity: Legendary}.Name())
	assert.True(t, Item{Kind: KindPet, Rarity: Junk}.Notable(), "every pet is news")
	assert.False(t, Item{Kind: KindPowerUp, Thing: "damage5", Rarity: Ultimate}.Notable())
	assert.Equal(t, "weapon", w.Slot())
	assert.Equal(t, "", Item{Kind: KindKit}.Slot())
}

func TestThings(t *testing.T) {
	for id, th := range Things {
		assert.NotEmpty(t, th.Name, id)
		assert.NotEmpty(t, th.Desc, id)
		switch th.Kind {
		case KindPowerUp:
			assert.Positive(t, th.Cap, id)
		case KindChest:
			_, rich := RichChests[id]
			if _, tiered := TieredCrates[id]; id != "welcome" && !tiered && !rich { // the Welcome Pack and tiered crates need no key
				assert.Equal(t, KindKey, Things[th.Key].Kind, id)
			}
		case KindArtefact:
			assert.Positive(t, th.Cost, id)
			assert.LessOrEqual(t, float64(th.Cost), 2.0*MaxAdrenaline, id) // the most five Energy power-ups hold
			assert.NotEmpty(t, th.Effect, id)
			if th.Effect == EffectDamage {
				assert.Greater(t, th.Boost, 1, id)
			}
		}
	}
	for _, table := range [][]weighted{powerUpTable, extraTable, artefactTable} {
		for _, e := range table {
			if e.id != "powerup" && e.id != "artefact" {
				_, ok := Things[e.id]
				assert.True(t, ok, e.id)
			}
		}
	}
}

func TestDescribe(t *testing.T) {
	assert.Equal(t, "Legendary", Legendary.String())
	assert.Equal(t, "Ultimate", Ultimate.String())
}
