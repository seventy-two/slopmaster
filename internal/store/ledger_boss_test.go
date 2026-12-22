package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/seventy-two/slopmaster/internal/ingest"
)

// TestBossSources: the breakdown on Your boss always adds up to the damage
// on it, through kills, overflow and poison, and names each source.
func TestBossSources(t *testing.T) {
	s := openTestStore(t)
	gun := wop()
	gun.Weapon.PowerUps = []string{"poison", "poison", "crit"}
	wearNew(t, s, "a", gun)
	kills, poisoned := 0, false
	var before int
	for i := range 40 {
		h := hit(uint64(i+1), "a", 60+i*20)
		h.At = t0.Add(time.Duration(i) * time.Minute)
		require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
		_, err := s.ApplyPoison(h.At.Add(50 * time.Second))
		require.NoError(t, err)

		var ladder int
		var on, sum int64
		require.NoError(t, s.db.QueryRow(`SELECT ladder, ladder_dmg FROM users WHERE id = 'a'`).Scan(&ladder, &on))
		src, err := s.bossSources("a", h.At)
		require.NoError(t, err)
		for _, x := range src {
			sum += x.Boss
			assert.NotEmpty(t, x.Name)
			assert.GreaterOrEqual(t, x.Boss, int64(0))
			poisoned = poisoned || x.Source == "poison" && x.Boss > 0
		}
		require.Equal(t, on, sum, "after hit %d", i)
		if ladder > before {
			kills++
		}
		before = ladder
	}
	assert.Positive(t, kills)
	assert.True(t, poisoned)
	var n int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(DISTINCT ladder) FROM boss_dmg`).Scan(&n))
	assert.LessOrEqual(t, n, 1, "only the current boss is kept")
}
