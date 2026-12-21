package game

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRollRarityDistribution(t *testing.T) {
	count := func(luck float64) map[Rarity]int {
		r := rand.New(rand.NewPCG(1, 2))
		got := map[Rarity]int{}
		for i := 0; i < 1000000; i++ {
			got[RollRarity(r, luck)]++
		}
		return got
	}
	plain := count(0)
	want := map[Rarity]float64{Junk: 450000, Common: 250000, Superior: 150000, Heroic: 80000, Fabled: 40000,
		Eternal: 15000, Mythic: 8000, Ancient: 4000, Legendary: 2000, Ultimate: 1000}
	for r, n := range want {
		assert.InEpsilon(t, n, plain[r], 0.1, r.String())
	}
	lucky := count(1)
	assert.InEpsilon(t, 2500, lucky[Ultimate], 0.1)
	assert.Less(t, lucky[Junk], plain[Junk])
}

func TestTiers(t *testing.T) {
	assert.Len(t, Tiers, int(Ultimate)+1)
	assert.Equal(t, "#e65a5a", Mythic.Color())
	assert.False(t, Eternal.Notable())
	assert.True(t, Mythic.Notable())
	assert.True(t, Ultimate.Notable())
	assert.Equal(t, "Unknown", Rarity(99).String())
}

// Review 3 (16 Dec 2026).
func TestLuckPastFull(t *testing.T) {
	mythicPlus := func(luck float64) float64 {
		c := RarityChances(luck)
		return c[Mythic] + c[Ancient] + c[Legendary] + c[Ultimate]
	}
	assert.InDelta(t, 0.0375, mythicPlus(1), 1e-9)
	assert.InDelta(t, 0.0375*1.1, mythicPlus(1.25), 1e-9, "a Trophy past 100%: 10% likelier")
	assert.InDelta(t, 0.0375*1.42, mythicPlus(2.05), 1e-9, "a Void boss and a Trophy")
}
