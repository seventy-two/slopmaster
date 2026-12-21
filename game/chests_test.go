package game

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenChest(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	a := OpenChest(r, "artchest", 1, 0)
	require.Len(t, a, 1)
	assert.Equal(t, KindArtefact, a[0].Kind)
	assert.Len(t, OpenChest(r, "pupchest", 1, 0), 3)
	c := OpenChest(r, "crate", 1, 0)
	require.Len(t, c, 1)
	assert.False(t, c[0].Weapon.Cursed())
	assert.True(t, c[0].Weapon.Identified)
	assert.Nil(t, OpenChest(r, "nothing", 1, 0))
}

// TestTieredCrates: a tiered crate's weapon is at least its rarity, and the
// shop sells each for more than it sells back for.
func TestTieredCrates(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for id, floor := range TieredCrates {
		for i := 0; i < 200; i++ {
			got := OpenChest(r, id, 5, 0)
			require.Len(t, got, 1)
			assert.GreaterOrEqual(t, got[0].Rarity, floor, id)
			assert.True(t, got[0].Weapon.Identified)
		}
		assert.Greater(t, Price(id), SellValue(Item{Kind: KindWeapon, Rarity: Ultimate, Weapon: &Weapon{Identified: true}})*2, id)
	}
}

// TestRichChests: richer chests give the right kind of thing, and rare
// power-ups come out far more often than from a plain chest.
func TestRichChests(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	mega := func(id string) int {
		n := 0
		for i := 0; i < 3000; i++ {
			for _, it := range OpenChest(r, id, 1, 0) {
				if Things[it.Thing].Kind != KindPowerUp {
					t.Fatalf("%s gave %s", id, it.Thing)
				}
				if len(it.Thing) > 4 && it.Thing[:4] == "mega" {
					n++
				}
			}
		}
		return n
	}
	plain, rare, epic := mega("pupchest"), mega("pupchest2"), mega("pupchest3")
	assert.Greater(t, rare, 3*plain)
	assert.Greater(t, epic, rare)
	for _, id := range []string{"artchest2", "artchest3"} {
		got := OpenChest(r, id, 1, 0)
		require.Len(t, got, 1)
		assert.Equal(t, KindArtefact, Things[got[0].Thing].Kind)
	}
	sum := 0.0
	for _, o := range FlatOdds(true, 0.5) {
		sum += o.P
	}
	assert.InDelta(t, 1, sum, 1e-9)
}
