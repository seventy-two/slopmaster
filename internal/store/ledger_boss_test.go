package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/seventy-two/slopmaster/game"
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

// TestRaidSources: each player's raid breakdown adds up to their damage on
// the raid boss, through Vorpals, poison, Rally, Overheat and kills, and only
// the newest boss is kept.
func TestRaidSources(t *testing.T) {
	was := overheatOn
	overheatOn = true
	defer func() { overheatOn = was }()
	s := openTestStore(t)
	gun := wop()
	gun.Weapon.PowerUps = []string{"poison", "poison", "crit", "vorpal", "thorns"}
	wearNew(t, s, "a", gun)
	wearNew(t, s, "b", weapon(5, true, "damage", "poison"))
	require.NoError(t, startEffect(s.db, "a", game.EffectVorpal, t0))
	for _, u := range []string{"a", "b"} { // nobody gets knocked out
		require.NoError(t, startEffect(s.db, u, game.EffectShield, t0))
	}
	seen, raids := map[string]bool{}, map[int]bool{}
	for i := range 160 {
		h := hit(uint64(i+1), []string{"a", "b"}[i%2], 60+i%200)
		h.At = t0.Add(time.Duration(i) * 20 * time.Second)
		require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
		_, err := s.ApplyPoison(h.At.Add(10 * time.Second))
		require.NoError(t, err)
		idx, _, _, err := currentRaid(s.db)
		require.NoError(t, err)
		raids[idx] = true
		top, err := s.raidTop(idx)
		require.NoError(t, err)
		for _, p := range top {
			var sum int64
			for _, x := range p.Sources {
				sum += x.N
				seen[x.Source] = true
				assert.NotEmpty(t, x.Name, x.Source)
			}
			require.Equal(t, p.Dmg, sum, "%s after hit %d", p.Name, i)
		}
	}
	for _, src := range []string{"direct", "crit", "poison", "rally", "vorpal"} {
		assert.True(t, seen[src], src)
	}
	assert.Greater(t, len(raids), 1, "at least one kill")
	var n int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(DISTINCT raid) FROM raid_src`).Scan(&n))
	assert.LessOrEqual(t, n, 1)
}
