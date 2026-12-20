package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Season 3 balance changes (20 Dec 2026, the user's picks from the
// Season 3 proposal): R1-R5, R8, R10-R12 and bugs B1, B3, B5-B7.

// TestNewSeasonKeepsOlderSeasons (B1): the hall the old database already had
// (Season 1's table, in Season 2's database) comes across with the season
// just ended, so every past season stays on the Season tab.
func TestNewSeasonKeepsOlderSeasons(t *testing.T) {
	dir := t.TempDir()
	old := openTestStore(t)
	require.NoError(t, old.Apply([]Hit{hit(1, "a", 30)}, Cursor{}))
	_, err := old.db.Exec(`INSERT INTO hall_meta (season, raids, biggest, ended) VALUES (?, 61, 123456, ?)`, game.Season-2, t0.Add(-time.Hour).Unix())
	require.NoError(t, err)
	_, err = old.db.Exec(`INSERT INTO hall (season, rank, name, boss, level, raid_dealt, raid_kills, weapon) VALUES (?, 1, 'Old hand', 450, 80, 999, 61, 'Ultimate Link Gun')`, game.Season-2)
	require.NoError(t, err)
	oldPath := filepath.Join(dir, "old.db")
	_, err = old.db.Exec(`VACUUM INTO ?`, oldPath)
	require.NoError(t, err)

	newPath := filepath.Join(dir, "new.db")
	_, err = NewSeason(oldPath, newPath, t0)
	require.NoError(t, err)
	s, err := OpenStore(newPath)
	require.NoError(t, err)
	defer s.Close()
	past, err := s.pastSeasons()
	require.NoError(t, err)
	require.Len(t, past, 2)
	assert.Equal(t, game.Season-1, past[0].Season, "the season just ended, newest first")
	assert.Equal(t, game.Season-2, past[1].Season)
	assert.Equal(t, 61, past[1].Raids)
	assert.Equal(t, int64(123456), past[1].Biggest)
	require.Len(t, past[1].Rows, 1)
	assert.Equal(t, "Old hand", past[1].Rows[0].Name)
	assert.Equal(t, 450, past[1].Rows[0].Boss)

	// And again: a fourth season keeps all three.
	next := filepath.Join(dir, "next.db")
	_, err = NewSeason(newPath, next, t0.Add(time.Hour))
	require.NoError(t, err)
	s2, err := OpenStore(next)
	require.NoError(t, err)
	defer s2.Close()
	var n int
	require.NoError(t, s2.db.QueryRow(`SELECT COUNT(*) FROM hall_meta`).Scan(&n))
	assert.Equal(t, 2, n, "the copy's own season isn't written twice")
}

// TestBiggestBossIsAsSpawned (B5): a raid boss that tired out counts in the
// season's "biggest" at the hit points it spawned with.
func TestBiggestBossIsAsSpawned(t *testing.T) {
	s := openTestStore(t)
	_, err := s.db.Exec(`UPDATE raids SET power = 4, variant = 'mecha' WHERE idx = 0`)
	require.NoError(t, err)
	// 4 hours old: worn out, so the next hit kills it.
	h := hit(1, "a", 10)
	h.At = t0.Add(4*time.Hour + time.Minute)
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	n, big, err := biggestRaid(s.db)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	want := game.Raid(0).With(game.Mecha).Scaled(4).HP
	assert.Equal(t, want, big)
	var dmg int64
	require.NoError(t, s.db.QueryRow(`SELECT dmg FROM raids WHERE idx = 0`).Scan(&dmg))
	assert.Equal(t, want, dmg)
	sv, err := s.SeasonData("", h.At)
	require.NoError(t, err)
	assert.Equal(t, want, sv.Biggest)

	// A database from before the fix (dmg = what was left) reads the same.
	_, err = s.db.Exec(`UPDATE raids SET dmg = 1 WHERE idx = 0`)
	require.NoError(t, err)
	_, big, err = biggestRaid(s.db)
	require.NoError(t, err)
	assert.Equal(t, want, big)
}
