package store

import (
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWallCarriesOn (T7): the wall moves 2 bosses a raid kill from where it
// was when the pace changed (migration 25), never back.
func TestWallCarriesOn(t *testing.T) {
	s := openTestStore(t)
	// The live shape: raid boss 19 up, the wall at 10 + 5 x 19 = 105.
	_, err := s.db.Exec(`UPDATE raids SET ended = 1 WHERE idx = 0`)
	require.NoError(t, err)
	_, err = s.db.Exec(`INSERT INTO raids (idx, started) VALUES (19, ?)`, t0.Unix())
	require.NoError(t, err)
	_, err = s.db.Exec(migrations[25-1])
	require.NoError(t, err)
	v, ok, err := getMeta(s.db, "wall_base")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "105,19", v)
	w, err := wallOf(s.db)
	require.NoError(t, err)
	assert.Equal(t, 105, w)
	w, err = wallAt(s.db, 22)
	require.NoError(t, err)
	assert.Equal(t, 111, w, "2 a raid kill from there")

	// A new database (no raid yet at migration time) starts at the start.
	s2 := openTestStore(t)
	_, ok, err = getMeta(s2.db, "wall_base")
	require.NoError(t, err)
	assert.False(t, ok)
	w, err = wallOf(s2.db)
	require.NoError(t, err)
	assert.Equal(t, game.WallStart, w)
}

// TestWall (S10): a raid kill moves the wall, and anyone whose damage is
// now past their boss's cheaper HP moves on at once.
func TestWallMovesOnARaidKill(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("p", "Name p"))
	hpNow, hpAfter := game.Ladder(14, game.Wall(0)).HP, game.Ladder(14, game.Wall(1)).HP
	require.Greater(t, hpNow, hpAfter)
	_, err := s.db.Exec(`UPDATE users SET ladder = 14, ladder_dmg = ? WHERE id = 'p'`, hpAfter+1)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", game.RaidBaseHP)}, ingest.Cursor{}))
	assert.Equal(t, 16, ladderOf(t, s, "p"), "boss 15 died to the damage already on it")
	st, err := s.State("", t0)
	require.NoError(t, err)
	assert.Equal(t, game.Wall(1), st.Threat.Wall)
}

func TestLadderKillDropsLootAndCarriesOver(t *testing.T) {
	s := openTestStore(t)
	// Boss 1 has 200 HP, Boss 2 207 (621 even as a Void variant): 2,000
	// characters kills both and goes on, whatever the crit or variant.
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 2000)}, ingest.Cursor{}))
	st, err := s.State("a", t0)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, st.Me.Boss.Idx, 2)
	assert.Positive(t, st.Me.Boss.Dmg)
	assert.GreaterOrEqual(t, len(st.Me.Items), st.Me.Boss.Idx, "an item per kill")
	for _, it := range st.Me.Items {
		assert.False(t, it.Equipped)
		if it.Kind == game.KindWeapon {
			assert.NotEmpty(t, it.RarityName)
		}
		assert.Regexp(t, `^((Mega|Mecha|Nuclear|Void)-)?Boss ([1-9]|1[0-9])$`, it.Source)
	}
	var ladderKills int
	for _, k := range st.Kills {
		if k.Kind == "ladder" {
			ladderKills++
			assert.Equal(t, "Name a", k.User)
		}
	}
	assert.Equal(t, st.Me.Boss.Idx, ladderKills)
}

// TestCatchUpLadders: damage already past a boss's HP (after a rebalance
// lowered it) kills it straight away, carrying the rest up the ladder.
func TestCatchUpLadders(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 20), hit(2, "b", 20)}, ingest.Cursor{}))
	_, err := s.db.Exec(`UPDATE users SET ladder = 0, ladder_variant = '', ladder_dmg = ? WHERE id = 'a'`,
		game.Ladder(0, game.WallStart).HP+game.Ladder(1, game.WallStart).HP+game.Ladder(2, game.WallStart).HP+10)
	require.NoError(t, err)
	n, err := s.CatchUpLadders(t0)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "only a was past their boss")
	var ladder int
	var dmg int64
	require.NoError(t, s.db.QueryRow(`SELECT ladder, ladder_dmg FROM users WHERE id = 'a'`).Scan(&ladder, &dmg))
	assert.GreaterOrEqual(t, ladder, 1, "at least boss 1 died")
	assert.Less(t, dmg, game.Ladder(ladder, game.WallStart).HP*3, "the rest carried on")
	var kills int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM kills WHERE kind = 'ladder' AND user = 'a'`).Scan(&kills))
	assert.Equal(t, ladder, kills)
	n, err = s.CatchUpLadders(t0)
	require.NoError(t, err)
	assert.Zero(t, n, "nothing left to catch up")
}
