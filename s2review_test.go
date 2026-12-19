package main

import (
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Season 2 review (19 Dec 2026): bugs B1-B7, tweaks T1-T11 and
// mechanics M1-M7, all signed off by the user.

// TestPoisonTicksRollTheirOwnDice (B1): two poison kills, each after the
// queue has emptied, used to roll from the same row ID (1) and drop the
// same loot. Each tick's seed now comes from its message.
func TestPoisonTicksRollTheirOwnDice(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "poisonpp"))
	seeds := map[int64]bool{}
	var drops []string
	for i := range 2 {
		at := t0.Add(time.Duration(i) * time.Hour)
		// Almost all of the boss with the message, the rest by poison.
		boss := ladderBoss(t, s, "a")
		h := hit(uint64(1000+i), "a", int(boss.HP)*2/5)
		h.At = at
		require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
		var id, seed int64
		require.NoError(t, s.db.QueryRow(`SELECT id, seed FROM poison ORDER BY id LIMIT 1`).Scan(&id, &seed))
		assert.Equal(t, int64(1), id, "the queue starts again at 1")
		assert.NotZero(t, seed)
		assert.False(t, seeds[seed], "a fresh seed")
		seeds[seed] = true
		_, err := s.ApplyPoison(at.Add(10 * time.Minute))
		require.NoError(t, err)
		var d string
		require.NoError(t, s.db.QueryRow(`SELECT drops FROM kills WHERE kind = 'ladder' ORDER BY id DESC LIMIT 1`).Scan(&d))
		drops = append(drops, d)
	}
	require.Equal(t, 3, ladderOf(t, s, "a"))
	assert.NotEqual(t, drops[0], drops[1])
}

// ladderBoss is a player's ladder boss now.
func ladderBoss(t *testing.T, s *Store, user string) game.Boss {
	t.Helper()
	p, err := loadPlayer(s.db, user)
	require.NoError(t, err)
	return p.boss()
}
