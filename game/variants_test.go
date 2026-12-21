package game

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVariants(t *testing.T) {
	b := Ladder(3, WallStart).With(Mecha)
	assert.Equal(t, "Mecha-Boss 4", b.Name)
	assert.InDelta(t, 2*Ladder(3, WallStart).HP, b.HP, 10)
	assert.Equal(t, Mecha, b.Variant)
	assert.InDelta(t, 0.3, b.Luck, 1e-9)
	assert.Equal(t, Ladder(3, WallStart), Ladder(3, WallStart).With(Normal))

	r := rand.New(rand.NewPCG(4, 2))
	got := map[Variant]int{}
	for i := 0; i < 100000; i++ {
		got[RollVariant(r)]++
	}
	assert.InDelta(t, 15000, got[Mega], 600)
	assert.InDelta(t, 8000, got[Mecha], 500)
	assert.InDelta(t, 5000, got[Nuclear], 400)
	assert.InDelta(t, 2000, got[Void], 250)
	assert.InDelta(t, 70000, got[Normal], 800)
}

// TestStrongRaids: every sixth raid boss is Mecha or better.
func TestStrongRaids(t *testing.T) {
	assert.False(t, StrongRaid(0))
	assert.True(t, StrongRaid(5))
	assert.True(t, StrongRaid(11))
	r := rand.New(rand.NewPCG(1, 2))
	for range 1000 {
		v := RollStrongVariant(r)
		assert.Contains(t, []Variant{Mecha, Nuclear, Void}, v)
	}
}
