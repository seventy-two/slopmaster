package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSellValue(t *testing.T) {
	assert.Equal(t, int64(1), SellValue(Item{Kind: KindWeapon, Rarity: Junk, Weapon: &Weapon{}}))
	assert.Equal(t, int64(200+30), SellValue(Item{Kind: KindWeapon, Rarity: Mythic,
		Weapon: &Weapon{Power: true, Identified: true, Slots: 10, PowerUps: []string{"damage", "damage", "lucky"}}}))
	assert.Equal(t, int64(5000), SellValue(Item{Kind: KindWeapon, Rarity: Ultimate, Weapon: &Weapon{Identified: true}}))
	assert.Equal(t, int64(3750), SellValue(Item{Kind: KindWeapon, Rarity: Ultimate, Weapon: &Weapon{}}), "unidentified: a quarter off")
	assert.Zero(t, SellValue(Item{Kind: KindPet, Rarity: Ultimate}), "pets aren't for sale")
	for id := range Things {
		assert.Positive(t, SellValue(Item{Kind: Things[id].Kind, Thing: id}), id)
	}
}

func TestShopPrices(t *testing.T) {
	for _, s := range Shop {
		th, ok := Things[s.Thing]
		assert.True(t, ok, s.Thing)
		assert.Greater(t, s.Price, SellValue(Item{Kind: th.Kind, Thing: s.Thing}), "%s: buying costs more than selling pays", s.Thing)
	}
	assert.Equal(t, int64(0), Price("vorpal"))
}
