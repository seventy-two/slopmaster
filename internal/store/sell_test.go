package store

import (
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSellBare: Sell all sells every bag weapon with no power-ups slotted,
// whatever its rarity, and keeps the worn one and any with power-ups.
func TestSellBare(t *testing.T) {
	s := openTestStore(t)
	worn := wearNew(t, s, "a", weapon(1, true))
	ult := weapon(0, true)
	ult.Rarity = game.Ultimate
	give(t, s, "a", ult)
	give(t, s, "a", weapon(0, false))
	empty := wop()
	empty.Weapon.PowerUps = nil
	give(t, s, "a", empty)
	slotted := wop()
	slotted.Weapon.PowerUps = []string{"damage"}
	kept := give(t, s, "a", slotted)
	msg, err := s.SellBare("a")
	require.NoError(t, err)
	assert.Contains(t, msg, "Sold 3 weapons")
	left := mine(t, s, "a").Items
	assert.Len(t, left, 2)
	assert.NotNil(t, find(mine(t, s, "a"), worn))
	assert.NotNil(t, find(mine(t, s, "a"), kept))
	_, err = s.SellBare("a")
	_, refused := IsRefused(err)
	assert.True(t, refused)
}

// TestSellUnknownAnyRarity: the unidentified bulk sell reaches Ultimate.
func TestSellUnknownAnyRarity(t *testing.T) {
	s := openTestStore(t)
	ult := weapon(0, false)
	ult.Rarity = game.Ultimate
	give(t, s, "a", ult)
	msg, err := s.SellUnknown("a", game.Ultimate)
	require.NoError(t, err)
	assert.Contains(t, msg, "Sold 1 weapon ")

	// An unidentified Weapon of Power sells too (18 Dec 2026, the user).
	wop := weapon(0, true)
	wop.Rarity = game.Mythic
	wop.Weapon.Identified = false
	give(t, s, "a", wop)
	msg, err = s.SellUnknown("a", game.Ancient)
	require.NoError(t, err)
	assert.Contains(t, msg, "Sold 1 weapon ")
}

func TestSell(t *testing.T) {
	s := openTestStore(t)
	mythic := weapon(5, true, "damage", "lucky")
	mythic.Rarity = game.Mythic
	mythic.Weapon.Identified = true
	w := give(t, s, "a", mythic)
	pet := give(t, s, "a", game.PetOf(&game.PetDef{ID: "pet-x", Name: "X's Pet"}))
	key := give(t, s, "a", thing("redkey"))
	assert.Equal(t, int64(220), find(mine(t, s, "a"), w).Sell)
	assert.Zero(t, find(mine(t, s, "a"), pet).Sell)

	msg, err := s.Sell("a", key)
	require.NoError(t, err)
	assert.Equal(t, "Sold the Red Key for 20 slopcoin (20 in all).", msg)
	_, err = s.Sell("a", pet)
	refused(t, err, "Pets aren't for sale")
	_, err = s.Sell("b", w)
	assert.ErrorIs(t, err, ErrNotYours)

	_, err = s.Use("a", w, t0)
	require.NoError(t, err)
	assert.Zero(t, find(mine(t, s, "a"), w).Sell, "worn: not for sale")
	_, err = s.Sell("a", w)
	refused(t, err, "Take the")
	_, err = s.Unequip("a", "weapon", t0)
	require.NoError(t, err)
	msg, err = s.Sell("a", w)
	require.NoError(t, err)
	assert.Equal(t, "Sold the Minigun of Power +5 for 220 slopcoin (240 in all).", msg)
	me := mine(t, s, "a")
	assert.Equal(t, int64(240), me.Slopcoin)
	assert.Len(t, me.Items, 1, "only the pet is left")
}
