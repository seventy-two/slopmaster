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
// It hits both bosses once, as strong as the dry streak makes it, and ends the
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
			assert.Equal(t, 1, k, "one Vorpal a message")
			assert.True(t, v)
			assert.Contains(t, strings.Split(sp, ","), "echo")
			assert.InDelta(t, raid.HP/2, rd, float64(raid.HP)/50, "twice as strong at 400 dry")
			assert.GreaterOrEqual(t, ladderOf(t, s, "a"), 32, "two bosses at 400 dry")
			var dry int
			require.NoError(t, s.db.QueryRow(`SELECT vorpal_dry FROM users WHERE id = 'a'`).Scan(&dry))
			assert.Zero(t, dry)
		}
		return procs
	}
	assert.NotZero(t, run(true))
	assert.Zero(t, run(false), "no chance, no Vorpals")
}
