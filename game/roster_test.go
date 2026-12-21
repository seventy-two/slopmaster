package game

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoster(t *testing.T) {
	defer SetRoster(DefaultRoster)
	assert.Error(t, SetRoster(Roster{}))
	require.NoError(t, SetRoster(Roster{
		Ladder: []BossDef{{ID: "a", Name: "Alpha", Blurb: "first"}, {ID: "b", Name: "Beta"}},
		Raid:   []BossDef{{ID: "x", Name: "Xerxes"}, {ID: "y", Name: "Ymir"}},
	}))
	assert.Equal(t, Boss{ID: "a", Name: "Alpha", HP: 200, Blurb: "first"}, Ladder(0, WallStart))
	assert.Equal(t, "Beta", Ladder(1, WallStart).Name)
	assert.Equal(t, "Alpha", Ladder(2, WallStart).Name, "no round number when the ladder comes back round")
	assert.Equal(t, LadderHP(3, WallStart), Ladder(2, WallStart).HP, "HP follows the place, not the boss")
	assert.Equal(t, "Ymir", Raid(1).Name)
	assert.Equal(t, "Xerxes", Raid(2).Name)
	assert.Equal(t, int64(RaidBaseHP), Raid(0).HP)
}

// TestPool: with a pool, the ladder and the raids each meet every boss once
// a pass, in a fixed shuffled order, never the same boss twice running.
func TestPool(t *testing.T) {
	defer SetRoster(DefaultRoster)
	var pool []BossDef
	for i := range 7 {
		pool = append(pool, BossDef{ID: fmt.Sprint(i), Name: fmt.Sprint("B", i)})
	}
	require.NoError(t, SetRoster(Roster{Pool: pool}))
	for pass := range 5 {
		seen := map[string]bool{}
		for i := range 7 {
			seen[Ladder(pass*7+i, WallStart).ID] = true
		}
		assert.Len(t, seen, 7, "every boss once a pass")
	}
	for n := 1; n < 70; n++ {
		assert.NotEqual(t, Ladder(n-1, WallStart).ID, Ladder(n, WallStart).ID)
		assert.NotEqual(t, Raid(n-1).ID, Raid(n).ID)
	}
	assert.Equal(t, Ladder(12, WallStart), Ladder(12, WallStart), "fixed")
	same := 0
	for n := range 70 {
		if Ladder(n, WallStart).ID == Raid(n).ID {
			same++
		}
	}
	assert.Less(t, same, 30, "the ladder and the raids are shuffled apart")
}
