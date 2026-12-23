package store

import (
	"strings"
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEchoVorpal (23 Dec 2026, the user): an echo can be a Vorpal of its own.
// It hits both bosses, as strong as the dry streak makes it, and ends the
// streak; with no Vorpal chance, echoes never are.
func TestEchoVorpal(t *testing.T) {
	const n = 150
	run := func(vorpal bool) (procs int) {
		s := openTestStore(t)
		wearNew(t, s, "a", weapon(0, true, "echop", "echop", "echop", "echop"))
		require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
		require.NoError(t, startEffect(s.db, "a", game.EffectEcho, t0))
		if vorpal {
			require.NoError(t, startEffect(s.db, "a", game.EffectVorpal, t0))
		}
		_, err := s.db.Exec(`UPDATE effects SET until = until * 2`) // the whole test
		require.NoError(t, err)
		weak := game.Traits{Weak: []game.Trait{game.TraitVorpal}}.Encode()
		for i := 1; i <= n; i++ {
			_, err := s.db.Exec(`UPDATE raids SET traits = ?, dmg = 0 WHERE ended IS NULL`, weak)
			require.NoError(t, err)
			_, err = s.db.Exec(`UPDATE users SET ladder = 30, ladder_dmg = 0, ladder_traits = ?, vorpal_dry = 400 WHERE id = 'a'`, weak)
			require.NoError(t, err)
			_, _, raid, err := currentRaid(s.db)
			require.NoError(t, err)
			require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
			var v bool
			var rd int64
			var sp string
			require.NoError(t, s.db.QueryRow(`SELECT vorpal, raid, special FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&v, &rd, &sp))
			k := strings.Count(sp, "evorpal")
			if k == 0 {
				continue
			}
			procs++
			if k > 1 { // TestVorpalsAddUp
				continue
			}
			assert.True(t, v)
			assert.Contains(t, strings.Split(sp, ","), "echo")
			assert.InDelta(t, raid.HP/2, rd, float64(raid.HP)/50, "twice as strong at 400 dry")
			assert.GreaterOrEqual(t, ladderOf(t, s, "a"), 33, "two bosses at 400 dry")
			var dry int
			require.NoError(t, s.db.QueryRow(`SELECT vorpal_dry FROM users WHERE id = 'a'`).Scan(&dry))
			assert.Zero(t, dry)
		}
		return procs
	}
	assert.NotZero(t, run(true))
	assert.Zero(t, run(false), "no chance, no Vorpals")
}

// TestVorpalsAddUp (23 Dec 2026, the user): every Vorpal in a message counts,
// the message's own and its echoes'. The dry streak's power is the first's.
func TestVorpalsAddUp(t *testing.T) {
	for _, c := range []struct {
		dry   int
		power float64
	}{{0, 1}, {300, 1.5}} {
		s := openTestStore(t)
		ups := []string{"echop", "echop", "echop", "echop"}
		for range 20 {
			ups = append(ups, "vorpal")
		}
		wearNew(t, s, "a", weapon(0, true, ups...))
		require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
		require.NoError(t, startEffect(s.db, "a", game.EffectEcho, t0))
		_, err := s.db.Exec(`UPDATE effects SET until = until * 2`)
		require.NoError(t, err)
		several, booked := 0, 0
		for i := 1; i <= 400 && several < 3; i++ {
			_, err := s.db.Exec(`UPDATE raids SET traits = '', dmg = 0 WHERE ended IS NULL`)
			require.NoError(t, err)
			_, err = s.db.Exec(`UPDATE users SET ladder = 30, ladder_dmg = 0, ladder_traits = '', vorpal_dry = ? WHERE id = 'a'`, c.dry)
			require.NoError(t, err)
			raidIdx, _, raid, err := currentRaid(s.db)
			require.NoError(t, err)
			require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
			var rd int64
			var total int
			require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&rd))
			require.NoError(t, s.db.QueryRow(`SELECT hits FROM vorpals WHERE user = 'a' AND mega = 0`).Scan(&total))
			n := total - booked
			booked = total
			if n < 2 {
				continue
			}
			several++
			worth := c.power + float64(n-1)
			assert.InDelta(t, min(1, worth/4), float64(rd)/float64(raid.HP), 0.03, "%d at %d dry", n, c.dry)
			if after, _, _, err := currentRaid(s.db); err == nil && after == raidIdx { // a dead raid boss moves the wall
				assert.Equal(t, 31+int(worth), ladderOf(t, s, "a"), "%d at %d dry", n, c.dry)
			}
		}
		assert.Positive(t, several, "dry %d", c.dry)
	}
}
