package store

import (
	"math/rand/v2"
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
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
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 10)}, ingest.Cursor{}))
	for range 15 {
		give(t, s, "a", thing("damage"))
	}
	give(t, s, "a", thing("superecho"))
	give(t, s, "a", thing("dd"))

	_, err := s.PotAdd("a", "medkit", 0, t0)
	refused(t, err, "Only power-ups, artefacts and weapons")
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
	require.Len(t, st.Pots, 3)
	assert.Equal(t, 40, st.Pots[0].Points)
	assert.Equal(t, 16, st.Pots[0].N)
	assert.Zero(t, st.Pots[1].Points)

	msg, err = s.PotMelt("a", game.KindPowerUp, t0)
	require.NoError(t, err)
	assert.Equal(t, "The pot melts 40 points into a Power-up Chest and an Orange Key.", msg)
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

// TestWeaponPot: spare weapons go in by rarity, one at a time or all the
// plain ones up to a rarity; a melt makes three crates, and what's in them
// can't go back in.
func TestWeaponPot(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 10)}, ingest.Cursor{}))
	gun := func(r game.Rarity, pups ...string) int64 {
		it := weapon(0, true, pups...)
		it.Rarity = r
		return give(t, s, "a", it)
	}
	worn := gun(game.Ultimate)
	_, err := s.Use("a", worn, t0)
	require.NoError(t, err)
	_, err = s.PotWeapons("a", worn, 0)
	refused(t, err, "isn't in your bag")
	gun(game.Ancient)
	gun(game.Mythic)
	leg := gun(game.Legendary)
	slotted := gun(game.Ancient, "damage")

	msg, err := s.PotWeapons("a", 0, game.Ancient)
	require.NoError(t, err)
	assert.Equal(t, "2 weapons into the pot for 70 points (70 in all).", msg)
	_, err = s.PotWeapons("a", 0, game.Ancient)
	refused(t, err, "You have no weapons up to Ancient for the pot")
	msg, err = s.PotWeapons("a", leg, 0)
	require.NoError(t, err)
	assert.Contains(t, msg, "1 weapon into the pot for 100 points (170 in all)")
	_, err = s.PotWeapons("a", slotted, 0)
	require.NoError(t, err)

	msg, err = s.PotMelt("a", game.KindWeapon, t0)
	require.NoError(t, err)
	assert.Equal(t, "The pot melts 220 points into 3 Ancient Crates.", msg)
	crates := 0
	for _, it := range mine(t, s, "a").Items {
		if it.Thing == "crate7" {
			crates++
			_, err := s.Use("a", it.ID, t0)
			require.NoError(t, err)
		}
	}
	assert.Equal(t, 3, crates)
	fromPot := 0
	for _, it := range mine(t, s, "a").Items {
		if it.Kind == game.KindWeapon && !it.Equipped {
			assert.True(t, it.FromPot)
			assert.Zero(t, it.Pot)
			_, err := s.PotWeapons("a", it.ID, 0)
			refused(t, err, "came out of the pot")
			fromPot++
		}
	}
	assert.Equal(t, 3, fromPot)
	_, err = s.PotWeapons("a", 0, game.Ultimate)
	refused(t, err, "You have no weapons up to Ultimate for the pot")
}

// TestPotNeverFeedsItself: what a melt makes is worth fewer points than it
// cost, wherever it can go back in.
func TestPotNeverFeedsItself(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, kind := range []game.Kind{game.KindPowerUp, game.KindArtefact} {
		for _, tier := range potTiers(kind) {
			const n = 20000
			back := 0
			for range n * game.PotMakes(kind) {
				for _, it := range game.OpenChest(r, tier.Chest, 1, 0) {
					back += game.PotPointsOf(it)
				}
			}
			assert.Less(t, float64(back)/n, 0.8*float64(tier.Points), tier.Name)
		}
	}
}
