package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/seventy-two/slopmaster/internal/ingest"
)

// TestVorpalCounts: the Season tab's rolls, hits and longest dry streaks
// match the messages, for Vorpal and Mega Vorpal apart.
func TestVorpalCounts(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "vorpal", "megavorpal"))
	const n = 1500
	hits := [2]int64{}
	dry, best := [2]int64{}, [2]int64{}
	for i := range n {
		h := hit(uint64(i+1), "a", 1)
		h.At = t0.Add(time.Duration(i) * time.Second)
		require.NoError(t, s.Apply([]ingest.Hit{h, hit(uint64(i+1)+100000, "b", 1)}, ingest.Cursor{}))
		var now [2]int64
		require.NoError(t, s.db.QueryRow(`SELECT vorpal_dry, mega_dry FROM users WHERE id = 'a'`).Scan(&now[0], &now[1]))
		for k := range now {
			if now[k] == 0 {
				hits[k]++
			} else {
				assert.Equal(t, dry[k]+1, now[k])
			}
			dry[k], best[k] = now[k], max(best[k], now[k])
		}
	}
	v, err := s.vorpals("a")
	require.NoError(t, err)
	assert.Equal(t, []VorpalRow{{Name: "Name a", Rolls: n, Hits: hits[0], Best: best[0], Dry: dry[0], Me: true}}, v.Vorpal, "b has no Vorpal, so no row")
	assert.Equal(t, []VorpalRow{{Name: "Name a", Rolls: n, Hits: hits[1], Best: best[1], Dry: dry[1], Me: true}}, v.Mega)
	assert.Positive(t, hits[0])
	assert.Positive(t, hits[1])
}
