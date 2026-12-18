package main

import (
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVorpalBeforeTheWall: before the wall a Vorpal kills two of your bosses
// and takes a quarter of the raid boss.
func TestVorpalBeforeTheWall(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "vorpal"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
	require.NoError(t, startEffect(s.db, "a", game.EffectVorpal, t0))
	procs := 0
	for i := 1; i <= 600 && procs < 2; i++ {
		_, _, raid, err := currentRaid(s.db)
		require.NoError(t, err)
		before := ladderOf(t, s, "a")
		require.NoError(t, s.Apply([]Hit{hit(uint64(i), "a", 1)}, Cursor{}))
		var v bool
		var rd int64
		require.NoError(t, s.db.QueryRow(`SELECT vorpal, raid FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&v, &rd))
		if !v || before+2 > game.Wall(0) {
			continue
		}
		procs++
		assert.Equal(t, before+2, ladderOf(t, s, "a"), "two bosses down")
		assert.GreaterOrEqual(t, rd, raid.HP/4, "a quarter of the raid boss")
		assert.Less(t, rd, raid.HP/3)
	}
	assert.Positive(t, procs)
}
