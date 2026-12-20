package main

import (
	"math/rand/v2"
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

// ledgerN is a player's ledger total for a key (all days).
func ledgerN(t *testing.T, s *Store, user, key string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, s.db.QueryRow(`SELECT COALESCE(SUM(n), 0) FROM ledger WHERE user = ? AND key = ?`, user, key).Scan(&n))
	return n
}

// TestPoisonForADeadBossIsDropped (B3): poison queued on a raid boss that
// then dies doesn't land on the next one; the ladder part still lands.
func TestPoisonForADeadBossIsDropped(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "poisonpp"))
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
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

func ladderDealt(t *testing.T, s *Store, user string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, s.db.QueryRow(`SELECT dealt FROM users WHERE id = ?`, user).Scan(&n))
	return n
}

// TestLedgerBooksWhatLanded (B6): a poison tick bigger than what's left of
// the raid boss is booked at what it took off.
func TestLedgerBooksWhatLanded(t *testing.T) {
	s := openTestStore(t)
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, "a", "Name a"))
	require.NoError(t, touchUser(tx, "b", "Name b"))
	require.NoError(t, dealRaid(tx, "b", boss.HP-100, rand.New(rand.NewPCG(1, 2)), t0))
	_, err = tx.Exec(`INSERT INTO poison (user, raid, ladder, due, seed, raid_idx) VALUES ('a', 5000, 0, ?, 7, 0)`, t0.Unix())
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	_, err = s.ApplyPoison(t0.Add(time.Second))
	require.NoError(t, err)
	assert.Equal(t, int64(100), ledgerN(t, s, "a", "raid:poison"))
	var fed int64
	require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits WHERE kind = 'poison' ORDER BY id DESC LIMIT 1`).Scan(&fed))
	assert.Equal(t, int64(100), fed, "the feed shows it too")
}

// TestVampireHealsOnWhatLanded (B7): lifesteal counts only the damage that
// landed, not what was lost past a kill.
func TestVampireHealsOnWhatLanded(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "vampire", "vampire", "vampire", "vampire"))
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, "b", "Name b"))
	// Leave a twentieth of the boss: half a tenth.
	require.NoError(t, dealRaid(tx, "b", boss.HP-boss.HP/20, rand.New(rand.NewPCG(1, 2)), t0))
	require.NoError(t, tx.Commit())
	require.NoError(t, setHP(s.db, "a", 1, t0))
	// A hit worth the whole boss: it kills, and everyone is healed to full
	// anyway, so check the heal itself first.
	v, err := loadVitals(s.db, "a", t0)
	require.NoError(t, err)
	lo := game.LoadoutOf(weapon(0, true, "vampire", "vampire", "vampire", "vampire").Weapon)
	assert.InDelta(t, game.Heal(boss.HP/20, boss.HP, v.max, lo), float64(v.max)*0.8*0.5, 1e-9)
	tx, err = s.db.Begin()
	require.NoError(t, err)
	landed, err := dealRaidAs(tx, "a", boss.HP, true, rand.New(rand.NewPCG(1, 3)), t0)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	assert.Equal(t, boss.HP/20, landed, "what a killing hit landed")
}

// TestUnequip (B7) still takes a weapon off, now in a transaction.
func TestUnequipInATransaction(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(2, false))
	msg, err := s.Unequip("a", "weapon", t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "put the")
	w, err := wornWeapon(s.db, "a")
	require.NoError(t, err)
	assert.Nil(t, w)
	_, err = s.Unequip("a", "weapon", t0)
	refused(t, err, "You aren't wearing anything there.")
}
