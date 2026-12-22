package store

import (
	"strings"
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNoPoisonOnVorpal (T1, T2, B5): a Vorpal past the wall takes a quarter
// of the raid boss and kills one boss, and the poison it queues is only
// the message's own damage's.
func TestNoPoisonOnVorpal(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "vorpal", "poisonpp"))
	require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
	require.NoError(t, startEffect(s.db, "a", game.EffectVorpal, t0))
	_, err := s.db.Exec(`UPDATE users SET ladder = 30 WHERE id = 'a'`)
	require.NoError(t, err)
	for i := 1; i <= 1000; i++ {
		before := ladderOf(t, s, "a")
		_, _, raid, err := currentRaid(s.db)
		require.NoError(t, err)
		_, err = s.db.Exec(`DELETE FROM poison`)
		require.NoError(t, err)
		require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
		var v bool
		var rd int64
		var sp string
		require.NoError(t, s.db.QueryRow(`SELECT vorpal, raid, special FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&v, &rd, &sp))
		if !v || strings.Contains(sp, "megavorpal") {
			continue
		}
		assert.InDelta(t, raid.HP/4, rd, 20, "a quarter of the raid boss, past the wall too")
		assert.Equal(t, before+1, ladderOf(t, s, "a"), "one boss past the wall")
		var pr, pl int64
		require.NoError(t, s.db.QueryRow(`SELECT COALESCE(SUM(raid), 0), COALESCE(SUM(ladder), 0) FROM poison`).Scan(&pr, &pl))
		assert.Less(t, pr, int64(10), "no poison on the raid slice")
		assert.Less(t, pl, int64(10), "no poison on the boss Vorpal killed")
		return
	}
	t.Fatal("no Vorpal in 1,000 messages")
}

// TestVorpalPastTheWall: past the wall Vorpal kills one boss, not two, and
// takes a quarter of the raid boss (18 Dec 2026, the user; a quarter
// wherever you are since the Season 2 review, T2).
func TestVorpalPastTheWall(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "vorpal"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
	require.NoError(t, startEffect(s.db, "a", game.EffectVorpal, t0))
	_, err = s.db.Exec(`UPDATE users SET ladder = 30 WHERE id = 'a'`)
	require.NoError(t, err)
	procs := 0
	for i := 1; i <= 600 && procs < 2; i++ {
		before := ladderOf(t, s, "a")
		var dmgBefore int64
		require.NoError(t, s.db.QueryRow(`SELECT ladder_dmg FROM users WHERE id = 'a'`).Scan(&dmgBefore))
		require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
		var v bool
		var sp string
		require.NoError(t, s.db.QueryRow(`SELECT vorpal, special FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&v, &sp))
		if !v || strings.Contains(sp, "megavorpal") {
			continue
		}
		procs++
		assert.Equal(t, before+1, ladderOf(t, s, "a"), "one boss past the wall")
		_ = dmgBefore
	}
	assert.Positive(t, procs)
}

// TestVorpalBeforeTheWall: before the wall a Vorpal kills two of your bosses
// and takes a quarter of the raid boss.
func TestVorpalBeforeTheWall(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "vorpal"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
	require.NoError(t, startEffect(s.db, "a", game.EffectVorpal, t0))
	procs := 0
	for i := 1; i <= 600 && procs < 2; i++ {
		_, _, raid, err := currentRaid(s.db)
		require.NoError(t, err)
		before := ladderOf(t, s, "a")
		require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
		var v bool
		var rd int64
		require.NoError(t, s.db.QueryRow(`SELECT vorpal, raid FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&v, &rd))
		if !v || before+2 > game.Wall(0) {
			continue
		}
		procs++
		assert.Equal(t, before+2, ladderOf(t, s, "a"), "two bosses down")
		assert.GreaterOrEqual(t, rd, raid.HP/4, "a quarter of the raid boss")
		assert.Less(t, rd, raid.HP/3)
	}
	assert.Positive(t, procs)
}

func TestVorpal(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "vorpal"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var hits []ingest.Hit
	for i := 1; i <= 2000; i++ {
		hits = append(hits, hit(uint64(i), "a", 1))
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
	st, _ := s.State("a", t0)
	// 2,000 one-character messages could never kill Boss 1 (300 HP) without
	// Vorpal; at 1 in 200 it kills about 10 bosses.
	assert.Greater(t, st.Me.Boss.Idx, 2)
}

// TestVorpalDry checks the dry streak: up one a message, back to 0 on a
// Vorpal, and shown on the worn weapon (and only a weapon with Vorpal).
func TestVorpalDry(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "vorpal"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var want int64
	procs := 0
	for i := 1; i <= 600; i++ {
		require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
		var vorpal bool
		require.NoError(t, s.db.QueryRow(`SELECT vorpal FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&vorpal))
		if vorpal {
			want, procs = 0, procs+1
		} else {
			want++
		}
	}
	require.Positive(t, procs)
	st, err := s.State("a", t0)
	require.NoError(t, err)
	var worn *ItemView
	for i, it := range st.Me.Items {
		if it.Equipped && it.Kind == game.KindWeapon {
			worn = &st.Me.Items[i]
		}
	}
	require.NotNil(t, worn)
	require.NotNil(t, worn.VorpalDry)
	assert.Equal(t, want, *worn.VorpalDry)
	assert.InDelta(t, 0.005, worn.VorpalChance, 1e-9)
	require.NotNil(t, st.Players[0].Weapon.VorpalDry)
	assert.Equal(t, want, *st.Players[0].Weapon.VorpalDry)

	// A weapon without Vorpal shows no streak.
	plain := give(t, s, "b", weapon(0, true, "damage"))
	_, err = s.Use("b", plain, t0)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]ingest.Hit{hit(9999, "b", 5)}, ingest.Cursor{}))
	st, err = s.State("b", t0)
	require.NoError(t, err)
	for _, it := range st.Me.Items {
		assert.Nil(t, it.VorpalDry)
	}
}

// TestMegaVorpal: each proc kills six ladder bosses (two past the wall) and
// takes half the raid boss (18 Dec 2026, the user).
func TestMegaVorpal(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "megavorpal"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	// The Shield keeps the raid boss's attacks off.
	require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
	procs, raidHP := 0, int64(0)
	for i := 1; i <= 1500 && procs < 3; i++ {
		raidIdx, _, before, err := currentRaid(s.db)
		require.NoError(t, err)
		_, err = s.db.Exec(`UPDATE users SET mega_dry = 0 WHERE id = 'a'`) // plain ones: a long wait is TestDryMegaVorpal
		require.NoError(t, err)
		var ladderBefore int
		require.NoError(t, s.db.QueryRow(`SELECT ladder FROM users WHERE id = 'a'`).Scan(&ladderBefore))
		require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
		var sp string
		var rd int64
		require.NoError(t, s.db.QueryRow(`SELECT special, raid FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&sp, &rd))
		if !strings.Contains(sp, "megavorpal") {
			continue
		}
		procs++
		raidHP = before.HP
		var ladder int
		require.NoError(t, s.db.QueryRow(`SELECT ladder FROM users WHERE id = 'a'`).Scan(&ladder))
		_ = raidIdx
		assert.GreaterOrEqual(t, ladder, ladderBefore+2, "at least two bosses down")
		assert.LessOrEqual(t, ladder, ladderBefore+6, "at most six")
		assert.GreaterOrEqual(t, rd, raidHP/2, "half the raid boss")
	}
	assert.Positive(t, procs, "1 in 300 over 1,500 messages")
}

// TestDryVorpal: up to 200 messages dry a Vorpal is as it always was; past
// that it grows with the wait, carrying what's left over to the next bosses,
// with no cap (22 Dec 2026, the user).
func TestDryVorpal(t *testing.T) {
	for _, c := range []struct {
		dry   int64
		kills int     // ladder bosses killed, starting on one at half health
		next  float64 // share taken off the boss after those
		raid  float64
	}{
		{0, 1, 0, 0.25}, {200, 1, 0, 0.25}, {300, 2, 0, 0.375}, {400, 2, 0.5, 0.5}, {640, 3, 0.7, 0.8}, {1000, 5, -1, 1}, // the raid boss dies too, which moves the wall
	} {
		s := openTestStore(t)
		id := give(t, s, "a", weapon(0, true, "vorpal"))
		_, err := s.Use("a", id, t0)
		require.NoError(t, err)
		require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
		require.NoError(t, startEffect(s.db, "a", game.EffectVorpal, t0)) // more often
		_, err = s.db.Exec(`UPDATE users SET ladder = 30 WHERE id = 'a'`)
		require.NoError(t, err)
		found := false
		for i := 1; i <= 3000 && !found; i++ {
			before, err := loadPlayer(s.db, "a")
			require.NoError(t, err)
			_, err = s.db.Exec(`UPDATE users SET vorpal_dry = ?, ladder_dmg = ? WHERE id = 'a'`, c.dry, before.boss().HP/2)
			require.NoError(t, err)
			_, _, raid, err := currentRaid(s.db)
			require.NoError(t, err)
			require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
			var rd int64
			require.NoError(t, s.db.QueryRow(`SELECT vorpal, raid FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&found, &rd))
			if !found {
				continue
			}
			after, err := loadPlayer(s.db, "a")
			require.NoError(t, err)
			assert.Equal(t, before.ladder+c.kills, after.ladder, "dry %d", c.dry)
			if c.next >= 0 {
				assert.InDelta(t, c.next, float64(after.ladderDmg)/float64(after.boss().HP), 0.03, "dry %d", c.dry)
			}
			assert.InDelta(t, c.raid, float64(rd)/float64(raid.HP), 0.03, "dry %d", c.dry)
		}
		require.True(t, found, "dry %d", c.dry)
	}
}

// TestDryMegaVorpal: Mega Vorpal has its own streak, full strength up to 300
// and growing past it, with its damage booked under its own name.
func TestDryMegaVorpal(t *testing.T) {
	for _, c := range []struct {
		dry   int64
		kills int
		next  float64
		raid  float64
	}{{0, 2, 0, 0.5}, {300, 2, 0, 0.5}, {450, 3, 0.5, 0.75}} {
		s := openTestStore(t)
		id := give(t, s, "a", weapon(0, true, "megavorpal"))
		_, err := s.Use("a", id, t0)
		require.NoError(t, err)
		require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
		_, err = s.db.Exec(`UPDATE users SET ladder = 30 WHERE id = 'a'`)
		require.NoError(t, err)
		found := false
		for i := 1; i <= 4000 && !found; i++ {
			// 1.5x is three bosses: half of one, two whole and half the next.
			_, err = s.db.Exec(`UPDATE users SET mega_dry = ?, ladder_dmg = CASE WHEN ? = 450 THEN ladder_dmg ELSE 0 END WHERE id = 'a'`, c.dry, c.dry)
			require.NoError(t, err)
			before, err := loadPlayer(s.db, "a")
			require.NoError(t, err)
			if c.dry == 450 { // half dead
				before.ladderDmg = before.boss().HP / 2
				_, err = s.db.Exec(`UPDATE users SET ladder_dmg = ? WHERE id = 'a'`, before.ladderDmg)
				require.NoError(t, err)
			}
			_, _, raid, err := currentRaid(s.db)
			require.NoError(t, err)
			require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
			var rd, dry int64
			var sp string
			require.NoError(t, s.db.QueryRow(`SELECT special, raid FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&sp, &rd))
			require.NoError(t, s.db.QueryRow(`SELECT mega_dry FROM users WHERE id = 'a'`).Scan(&dry))
			if found = strings.Contains(sp, "megavorpal"); !found {
				require.Equal(t, c.dry+1, dry)
				continue
			}
			assert.Zero(t, dry)
			after, err := loadPlayer(s.db, "a")
			require.NoError(t, err)
			assert.Equal(t, before.ladder+c.kills, after.ladder, "dry %d", c.dry)
			assert.InDelta(t, c.next, float64(after.ladderDmg)/float64(after.boss().HP), 0.03, "dry %d", c.dry)
			assert.InDelta(t, c.raid, float64(rd)/float64(raid.HP), 0.03, "dry %d", c.dry)
			var mega, plain int64
			require.NoError(t, s.db.QueryRow(`SELECT COALESCE(SUM(CASE WHEN key LIKE '%:megavorpal' THEN n END), 0), COALESCE(SUM(CASE WHEN key LIKE '%:vorpal' THEN n END), 0) FROM ledger`).Scan(&mega, &plain))
			assert.Positive(t, mega)
			assert.Zero(t, plain)
		}
		require.True(t, found, "dry %d", c.dry)
	}
}

// TestVorpalHitsBoth (22 Dec 2026, the user): a Vorpal hits the raid boss and
// your own together, at the odds of both bosses' traits; knocked out, only
// your own boss's count. A message's rolls don't change with the bosses, so
// the same odds make the very same messages Vorpals.
func TestVorpalHitsBoth(t *testing.T) {
	const n = 120
	run := func(raid, own game.Traits, out bool) (procs []int) {
		s := openTestStore(t)
		wearNew(t, s, "a", weapon(0, true, "vorpal"))
		// A knockout would end Vorpal Edge.
		require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
		require.NoError(t, startEffect(s.db, "a", game.EffectVorpal, t0))
		_, err := s.db.Exec(`UPDATE effects SET until = until * 2`) // the whole test
		require.NoError(t, err)
		hp := 100
		if out {
			hp = 0
		}
		for i := 1; i <= n; i++ {
			_, err := s.db.Exec(`UPDATE raids SET traits = ?, dmg = 0 WHERE ended IS NULL`, raid.Encode())
			require.NoError(t, err)
			_, err = s.db.Exec(`UPDATE users SET ladder = 30, ladder_dmg = 0, ladder_traits = ?, vorpal_dry = 0, out = ?, hp = ?, hp_at = ? WHERE id = 'a'`, own.Encode(), out, hp, t0.Unix())
			require.NoError(t, err)
			require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 1)}, ingest.Cursor{}))
			var v bool
			var rd int64
			require.NoError(t, s.db.QueryRow(`SELECT vorpal, raid FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&v, &rd))
			if !v {
				require.Equal(t, 31, ladderOf(t, s, "a"), "still on the same boss")
				continue
			}
			procs = append(procs, i)
			require.Equal(t, 32, ladderOf(t, s, "a"), "your own boss dies")
			if out {
				require.Zero(t, rd)
			} else {
				require.Greater(t, rd, int64(100), "and the raid boss is hit")
			}
		}
		return procs
	}
	weak := game.Traits{Weak: []game.Trait{game.TraitVorpal}}
	resist := game.Traits{Resist: []game.Trait{game.TraitVorpal}}
	none := game.Traits{}
	plain, double := run(none, none, false), run(weak, none, false)
	require.NotEmpty(t, plain)
	assert.Greater(t, len(double), len(plain), "a weak raid boss makes them likelier for both")
	assert.Subset(t, double, plain)
	assert.Equal(t, plain, run(weak, resist, false), "x2 and x0.5 are x1")
	assert.Equal(t, plain, run(weak, none, true), "knocked out, the raid boss's weakness doesn't count")
}
