package store

import (
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func botPlayer(t *testing.T, s *Store, coin int64) {
	t.Helper()
	h := hit(1, "bot", 50)
	h.Bot = true
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	setCoins(t, s, "bot", coin)
}

func equip(s *Store, id int64) error {
	_, err := s.db.Exec(`UPDATE items SET equipped = 1 WHERE id = ?`, id)
	return err
}

// TestBotFit: the power-ups that add the most go in first, and Lucky and
// its like never take the last slots.
func TestBotFit(t *testing.T) {
	w := &game.Weapon{Gun: "Minigun", Power: true, Identified: true, Slots: 7}
	does, order := botFit(w, []string{"lucky", "lucky", "lucky", "damage", "damage5", "vorpal"}, 1, game.Grid{})
	assert.Equal(t, []string{"vorpal", "damage5", "damage"}, order)
	assert.Greater(t, does, w.AllIn(1))
	assert.Empty(t, w.PowerUps, "the weapon itself isn't touched")
	_, order = botFit(w, []string{"lucky", "lucky", "lucky"}, 1, game.Grid{})
	assert.Len(t, order, 2, "five slots left for better")
}

// TestBotChangesGun: a better gun with junk in it isn't worth an empty one
// that would take the bag's power-ups further, and the choice settles.
func TestBotChangesGun(t *testing.T) {
	noShadows(t)
	s := openTestStore(t)
	botPlayer(t, s, 0)
	old := weapon(3, true, "damage", "lucky", "lucky", "lucky", "lucky", "lucky", "lucky", "lucky")
	old.Weapon.Identified = true
	oldID := give(t, s, "bot", old)
	require.NoError(t, equip(s, oldID))
	fresh := weapon(2, true)
	fresh.Weapon.Identified = true
	freshID := give(t, s, "bot", fresh)
	for _, id := range []string{"poisonpp", "megacrit", "megacritdmg"} {
		give(t, s, "bot", thing(id))
	}
	_, err := s.RunBots(t0)
	require.NoError(t, err)
	me := mine(t, s, "bot")
	it := find(me, freshID)
	assert.True(t, it.Equipped)
	assert.Len(t, it.PowerUps, 3)
	n, err := s.RunBots(t0)
	require.NoError(t, err)
	assert.Zero(t, n, "and that's that")
}

// TestBotSavesUp: a better gun it has nothing to put in yet stays in the
// bag, and is worn once the power-ups for it turn up.
func TestBotSavesUp(t *testing.T) {
	noShadows(t)
	s := openTestStore(t)
	botPlayer(t, s, 0)
	old := weapon(3, true, "damage5", "damage", "damage", "damage", "poison5", "poison", "poison", "crit")
	old.Weapon.Identified = true
	oldID := give(t, s, "bot", old)
	require.NoError(t, equip(s, oldID))
	better := weapon(6, true)
	better.Weapon.Identified = true
	betterID := give(t, s, "bot", better)
	worse := weapon(1, true)
	worse.Weapon.Identified = true
	worseID := give(t, s, "bot", worse)
	_, err := s.RunBots(t0)
	require.NoError(t, err)
	me := mine(t, s, "bot")
	assert.True(t, find(me, oldID).Equipped)
	ids := map[int64]bool{}
	for _, it := range me.Items {
		ids[it.ID] = true
	}
	assert.True(t, ids[betterID], "kept for later")
	assert.False(t, ids[worseID], "melted")
	for _, id := range []string{"poisonpp", "damage5", "poisonp"} {
		give(t, s, "bot", thing(id))
	}
	_, err = s.RunBots(t0)
	require.NoError(t, err)
	assert.True(t, find(mine(t, s, "bot"), betterID).Equipped)
}

// TestBotShops: a Medkit when knocked out, a kit for a gun fallen behind, a
// key for a chest, and a crate only with plenty left over.
func TestBotShops(t *testing.T) {
	w := &game.Weapon{Power: true, Slots: game.MaxSlots, Tier: 10}
	me := func(coin int64, out bool, things ...string) *MeView {
		m := &MeView{Slopcoin: coin, Out: out}
		for _, id := range things {
			m.Items = append(m.Items, ItemView{Kind: game.Things[id].Kind, Thing: id})
		}
		return m
	}
	assert.Equal(t, "medkit", botBuys(me(500, true), w, 10, false))
	assert.Empty(t, botBuys(me(500, true), w, 10, true), "Last Man Standing")
	assert.Empty(t, botBuys(me(100, true), w, 10, false), "can't afford one")
	assert.Equal(t, "gold", botBuys(me(500, false), w, 15, false))
	assert.Empty(t, botBuys(me(500, false), w, 14, false), "not far enough behind")
	assert.Equal(t, "redkey", botBuys(me(500, false, "artchest"), w, 10, false))
	assert.Empty(t, botBuys(me(500, false, "artchest", "redkey"), w, 10, false))
	assert.Equal(t, botTreat, botBuys(me(game.Price(botTreat)+botPurse, false), w, 10, false))
	assert.Empty(t, botBuys(me(game.Price(botTreat)+botPurse-1, false), w, 10, false))
	assert.Equal(t, "repair", botBuys(me(500, false), &game.Weapon{Level: -2}, 10, false))
	assert.Empty(t, botBuys(me(500, false), nil, 10, false), "no gun")
}

// TestBotMelts: guns too risky to try go in the pot, and at Ancient Crates
// it's melted and the crates opened.
func TestBotMelts(t *testing.T) {
	noShadows(t)
	s := openTestStore(t)
	botPlayer(t, s, 0)
	worn := weapon(3, true)
	worn.Weapon.Identified = true
	require.NoError(t, equip(s, give(t, s, "bot", worn)))
	for range 40 {
		it := weapon(1, false)
		it.Rarity = game.Fabled
		give(t, s, "bot", it)
	}
	_, err := s.RunBots(t0)
	require.NoError(t, err)
	_, err = s.RunBots(t0)
	require.NoError(t, err)
	guns := 0
	for _, it := range mine(t, s, "bot").Items {
		assert.NotEqual(t, "crate7", it.Thing)
		if it.Kind == game.KindWeapon {
			guns++
			assert.True(t, it.Equipped)
			assert.GreaterOrEqual(t, it.Rarity, game.Ancient)
		}
	}
	assert.Equal(t, 1, guns)
}
