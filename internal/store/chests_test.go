package store

import (
	"math/rand/v2"
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

// TestCratesUseLadderLuck (S9): a crate opened far up the ladder rolls
// better than one opened at the start.
func TestCratesUseLadderLuck(t *testing.T) {
	avg := func(luck float64) float64 {
		r := rand.New(rand.NewPCG(9, 9))
		total := 0
		for range 3000 {
			total += int(game.OpenChest(r, "crate", 1, luck)[0].Rarity)
		}
		return float64(total) / 3000
	}
	low, high := avg(0), avg(game.LadderLuck(99))
	assert.Greater(t, high, low+1, "boss 100's crate is a rarity or more better on average")
	assert.Equal(t, avg(0), avg(game.CrateLuck), "luck below CrateLuck counts as CrateLuck")
}

func TestChests(t *testing.T) {
	s := openTestStore(t)
	chest := give(t, s, "a", thing("pupchest"))
	assert.Equal(t, "Needs an Orange Key", find(mine(t, s, "a"), chest).Why)
	_, err := s.Use("a", chest, t0)
	refused(t, err, "You need an Orange Key")

	key := give(t, s, "a", thing("orangekey"))
	_, err = s.Use("a", key, t0)
	refused(t, err, "chest")
	msg, err := s.Use("a", chest, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "The Power-up Chest held: ")
	me := mine(t, s, "a")
	require.Len(t, me.Items, 3, "three power-ups; the chest and key are gone")
	for _, it := range me.Items {
		assert.Equal(t, game.KindPowerUp, it.Kind)
		assert.Equal(t, "a Power-up Chest", it.Source)
	}
}
