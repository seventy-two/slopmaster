package store

import (
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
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
		h := hit(uint64(1000+i), "a", int(boss.HP)*3/5)
		h.At = at
		require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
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

// TestPoisonForADeadBossIsDropped (B3): poison queued on a raid boss that
// then dies doesn't land on the next one; the ladder part still lands.
func TestPoisonForADeadBossIsDropped(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "poisonpp"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	var queued int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM poison WHERE raid_idx = 0`).Scan(&queued))
	require.Equal(t, PoisonTicks, queued)
	killRaidNow(t, s, "b")
	idx, _, _, err := currentRaid(s.db)
	require.NoError(t, err)
	require.Equal(t, 1, idx)
	dealtBefore := ladderDealt(t, s, "a")
	_, err = s.ApplyPoison(t0.Add(5 * time.Minute))
	require.NoError(t, err)
	_, dmg, _, err := currentRaid(s.db)
	require.NoError(t, err)
	assert.Zero(t, dmg, "the new boss takes none of it")
	assert.Greater(t, ladderDealt(t, s, "a"), dealtBefore, "your own boss still does")
	assert.Zero(t, ledgerN(t, s, "a", "raid:poison"), "nothing booked that didn't land")
}

func TestPoisonTicks(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "poison5", "poison", "poison", "poison", "poison", "poison"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	// 80% poison (Super Poison 30, five Poisons 50): 80 more damage over 4 ticks.
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "a", 100)}, ingest.Cursor{}))
	n, err := s.ApplyPoison(t0)
	require.NoError(t, err)
	assert.Zero(t, n, "nothing due yet")
	n, err = s.ApplyPoison(t0.Add(61 * time.Second))
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	n, err = s.ApplyPoison(t0.Add(5 * time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	st, _ := s.State("a", t0)
	var poison int64
	for _, h := range st.Hits {
		if h.Kind == "poison" {
			poison += h.Raid
		}
	}
	assert.Equal(t, int64(80), poison)
	assert.Equal(t, int64(180), st.Raid.Dmg)
}
