package main

import (
	"math/rand/v2"
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPotPoints: power-ups 1/3/8/25/100 by rarity, artefacts 10/25/60.
func TestPotPoints(t *testing.T) {
	for id, want := range map[string]int{
		"damage": 1, "crit": 1, "vampire": 1, "trophy": 3, "thorns": 3, "poisonp": 8, "opener": 8,
		"superecho": 25, "padding": 25, "megavorpal": 100, "megalucky": 100,
		"dd": 10, "td": 25, "taunt": 25, "qd": 60, "deadeye": 60, "medkit": 0,
	} {
		assert.Equal(t, want, game.PotPoints(id), id)
	}
	_, ok := game.PotTierFor(game.PowerUpPot, 19)
	assert.False(t, ok)
	for pts, chest := range map[int]string{20: "pupchest", 49: "pupchest", 50: "pupchest2", 299: "pupchest3", 5000: "pupchest4"} {
		tier, ok := game.PotTierFor(game.PowerUpPot, pts)
		require.True(t, ok)
		assert.Equal(t, chest, tier.Chest, pts)
	}
}

// TestMeltingPot: things go in for points, Melt empties the pot into the
// best chest it reaches (the cheapest with its key), the rest is lost.
func TestMeltingPot(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 10)}, Cursor{}))
	for range 15 {
		give(t, s, "a", thing("damage"))
	}
	give(t, s, "a", thing("superecho"))
	give(t, s, "a", thing("dd"))

	_, err := s.PotAdd("a", "medkit", 0, t0)
	refused(t, err, "Only power-ups and artefacts")
	_, err = s.PotAdd("a", "crit", 0, t0)
	refused(t, err, "no Crit")
	msg, err := s.PotAdd("a", "damage", 5, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "5 Damage into the pot for 5 points (5 in all)")
	_, err = s.PotMelt("a", game.KindPowerUp, t0)
	refused(t, err, "needs 20 points")
	_, err = s.PotAdd("a", "damage", 0, t0) // the other ten
	require.NoError(t, err)
	msg, err = s.PotAdd("a", "superecho", 0, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "(40 in all)")

	st, err := s.State("a", t0)
	require.NoError(t, err)
	require.Len(t, st.Pots, 2)
	assert.Equal(t, 40, st.Pots[0].Points)
	assert.Equal(t, 16, st.Pots[0].N)
	assert.Zero(t, st.Pots[1].Points)

	msg, err = s.PotMelt("a", game.KindPowerUp, t0)
	require.NoError(t, err)
	assert.Equal(t, "The pot melts 40 points into a Power-up Chest and its Orange Key.", msg)
	got := map[string]int{}
	for _, it := range mine(t, s, "a").Items {
		got[it.Thing]++
	}
	assert.Equal(t, map[string]int{"pupchest": 1, "orangekey": 1, "dd": 1}, got, "every power-up went in")
	st, err = s.State("a", t0)
	require.NoError(t, err)
	assert.Zero(t, st.Pots[0].Points, "melting empties the pot")
	assert.Equal(t, int64(1), ledgerN(t, s, "a", "forge"))

	// Artefacts have their own pot; 50 points is a Rare Artefact Chest.
	for range 4 {
		give(t, s, "a", thing("dd"))
	}
	_, err = s.PotAdd("a", "dd", 0, t0)
	require.NoError(t, err)
	msg, err = s.PotMelt("a", game.KindArtefact, t0)
	require.NoError(t, err)
	assert.Equal(t, "The pot melts 50 points into a Rare Artefact Chest.", msg)
}

// TestLegendaryChests: the pot's best chests beat the Epic ones.
func TestLegendaryChests(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	count := func(chest string) (n int) {
		for range 4000 {
			for _, it := range game.OpenChest(r, chest, 1, 0) {
				if game.RarePowerUp(it.Thing) || game.RareArtefact(it.Thing) {
					n++
				}
			}
		}
		return n
	}
	assert.Greater(t, count("pupchest4"), count("pupchest3"))
	assert.Greater(t, count("artchest4"), count("artchest3"))
}
