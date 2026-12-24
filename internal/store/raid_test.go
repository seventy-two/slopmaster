package store

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFinisher(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	killRaidNow(t, s, "b")
	ks, err := s.Announcements(0)
	require.NoError(t, err)
	require.Len(t, ks, 1)
	assert.Equal(t, "Name b", ks[0].Finisher)

	// A bot (or someone on autopilot) gets the extra but isn't named.
	_, err = s.db.Exec(`UPDATE users SET bot = 1 WHERE id = 'c'`)
	require.NoError(t, err)
	require.NoError(t, s.TouchUser("c", "Name c"))
	_, err = s.db.Exec(`UPDATE users SET bot = 1 WHERE id = 'c'`)
	require.NoError(t, err)
	killRaidNow(t, s, "c")
	ks, err = s.Announcements(ks[0].ID)
	require.NoError(t, err)
	require.Len(t, ks, 1)
	assert.Empty(t, ks[0].Finisher)
}

func TestFinisherGetsOneMoreExtra(t *testing.T) {
	// The same kill with and without the finisher's hit: one more item.
	count := func(finisher string) int {
		s := openTestStore(t)
		require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
		_, _, boss, _ := currentRaid(s.db)
		tx, _ := s.db.Begin()
		require.NoError(t, touchUser(tx, "b", "Name b"))
		require.NoError(t, touchUser(tx, "z", "Name z"))
		_, err := tx.Exec(`INSERT INTO raid_dmg (raid, user, dmg) VALUES (0, 'b', ?)`, boss.HP-50)
		require.NoError(t, err)
		_, err = killRaid(tx, 0, boss, finisher, rand.New(rand.NewPCG(7, 7)), t0)
		require.NoError(t, err)
		var n int
		require.NoError(t, tx.QueryRow(`SELECT count(*) FROM items WHERE user = 'b'`).Scan(&n))
		require.NoError(t, tx.Commit())
		return n
	}
	assert.Equal(t, count("z")+1, count("b"))
}

// TestNoRaidOverflow (T6): the killing hit ends at the kill, and the next
// raid boss takes no damage for its first minute.
func TestNoRaidOverflow(t *testing.T) {
	s := openTestStore(t)
	raidArrival = func() int64 { return game.RaidArrivalSecs }
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 3*game.RaidBaseHP)}, ingest.Cursor{}))
	idx, dmg, _, err := currentRaid(s.db)
	require.NoError(t, err)
	assert.Equal(t, 1, idx, "one kill, not three")
	assert.Zero(t, dmg)
	var dealt int64
	require.NoError(t, s.db.QueryRow(`SELECT raid_dealt FROM users WHERE id = 'a'`).Scan(&dealt))
	assert.Equal(t, int64(game.RaidBaseHP), dealt, "only what landed counts")

	st, err := s.State("", t0)
	require.NoError(t, err)
	assert.Equal(t, t0.Unix()+game.RaidArrivalSecs, st.Threat.Arrives, "on its way")
	h := hit(2, "a", 100)
	h.At = t0.Add(30 * time.Second)
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	_, dmg, _, err = currentRaid(s.db)
	require.NoError(t, err)
	assert.Zero(t, dmg, "not here yet")
	var raid int64
	require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits ORDER BY id DESC LIMIT 1`).Scan(&raid))
	assert.Zero(t, raid)

	h = hit(3, "a", 100)
	h.At = t0.Add(61 * time.Second)
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	_, dmg, _, err = currentRaid(s.db)
	require.NoError(t, err)
	assert.Equal(t, int64(110), dmg, "here now (100 at level 2: a quick kill pays a quarter of the XP)")
	st, err = s.State("", h.At)
	require.NoError(t, err)
	assert.Zero(t, st.Threat.Arrives)
	assert.Equal(t, h.At.Unix()-61+game.RaidArrivalSecs+game.TireTo, st.Threat.TireTo, "counted from its arrival")
}

// TestQuickKillsPayAQuarter (T8): a raid boss dead inside ten minutes of
// arriving pays a quarter of the XP.
func TestQuickKillsPayAQuarter(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 10), hit(2, "b", game.RaidBaseHP)}, ingest.Cursor{}))
	var xa, xb int64
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'a'`).Scan(&xa))
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'b'`).Scan(&xb))
	assert.Equal(t, int64(game.RaidKillXP+game.TopBonusXP)/4, xb)
	assert.Equal(t, int64(game.RaidKillXP+game.TopBonusXP)/4, xa, "both in the top three")

	// The next one (arrived at t0) killed 11 minutes on pays in full.
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	h := hit(3, "a", int(boss.HP))
	h.At = t0.Add(11 * time.Minute)
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'a'`).Scan(&xa))
	assert.Equal(t, int64(game.RaidKillXP+game.TopBonusXP)*5/4, xa)
}

// TestRaidBossesRollMutators (M3): about one raid boss in three, shown on
// the next boss in the kill.
func TestRaidBossesRollMutators(t *testing.T) {
	n := 0
	r := rand.New(rand.NewPCG(1, 2))
	seen := map[game.Mutator]bool{}
	for range 3000 {
		if m := game.RollMutator(r); m != game.NoMutator {
			n++
			seen[m] = true
		}
	}
	assert.InDelta(t, 1000, n, 80)
	assert.Len(t, seen, len(game.Mutators))

	s := openTestStore(t)
	rollMutator = func(game.RNG) game.Mutator { return game.Berserk }
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", game.RaidBaseHP)}, ingest.Cursor{}))
	st, err := s.State("", t0)
	require.NoError(t, err)
	assert.Equal(t, game.Berserk, st.Raid.Mutator)
	ks, err := s.kills(`WHERE k.kind = 'raid'`)
	require.NoError(t, err)
	assert.Equal(t, game.Berserk, ks[0].Next.Mutator)
}

// TestRaidBossTires (S4): from 3 hours old it loses HP evenly; at 4 hours
// the next hit of any size kills it, and its successor doesn't grow.
func TestRaidBossTires(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 200)}, ingest.Cursor{}))
	st, err := s.State("", t0.Add(3*time.Hour+30*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, int64(game.RaidBaseHP/2), st.Raid.HP, "half tired")
	assert.Equal(t, t0.Unix()+game.TireTo, st.Threat.TireTo)

	h := hit(2, "b", 1)
	h.At = t0.Add(4 * time.Hour)
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	_, ended := raidRow(t, s, 0)
	assert.True(t, ended, "one character finishes a tired boss")
	power, _ := raidRow(t, s, 1)
	assert.Equal(t, 1.0, power, "a boss that tired doesn't make the next bigger (never below size 1)")
}

// TestRaidSizedByTheFight (S5, T5): killed two and a half hours old, the
// next raid boss is 1.1 x 3.5 / 2.5 times the size.
func TestRaidSizedByTheFight(t *testing.T) {
	s := openTestStore(t)
	h := hit(1, "a", game.RaidBaseHP)
	h.At = t0.Add(2*time.Hour + 30*time.Minute)
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	power, _ := raidRow(t, s, 1)
	assert.InDelta(t, game.NextRaidSize(2*3600+30*60, 1), power, 1e-9)

	// The next, killed at 3 hours (before it tires), grows 1.1 x 3.5 / 3.
	var started int64
	require.NoError(t, s.db.QueryRow(`SELECT started FROM raids WHERE idx = 1`).Scan(&started))
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	h = hit(2, "a", int(boss.HP))
	h.At = time.Unix(started+3*3600, 0)
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	power2, ended := raidRow(t, s, 1)
	require.True(t, ended)
	next, _ := raidRow(t, s, 2)
	assert.InDelta(t, power2*game.RaidOnTarget*3.5/3, next, 1e-9, "beaten near the target: it grows a little")
}

// TestRally (S6): others in the fight raise your raid damage by a tenth
// each; bots don't count.
func TestRally(t *testing.T) {
	alone := openTestStore(t)
	require.NoError(t, alone.Apply([]ingest.Hit{hit(50, "a", 100)}, ingest.Cursor{}))

	together := openTestStore(t)
	bot := hit(3, "bot", 10)
	bot.Bot = true
	require.NoError(t, together.Apply([]ingest.Hit{hit(1, "b", 10), hit(2, "c", 10), bot, hit(50, "a", 100)}, ingest.Cursor{}))
	rd := func(s *Store) int64 {
		var n int64
		require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits WHERE user = 'a'`).Scan(&n))
		return n
	}
	assert.Equal(t, int64(float64(rd(alone))*1.2), rd(together), "b and c rally, the bot doesn't")
	st, err := together.State("a", t0)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"Name b", "Name c"}, st.Threat.Rally)
	assert.InDelta(t, 0.2, st.Threat.RallyBonus, 1e-9)
	assert.Equal(t, 0.5, game.Rally(9), "at most +50%")
}

// TestCatchUpXP (S7): a player under half the top hitter's level gets
// double XP from a raid kill.
func TestCatchUpXP(t *testing.T) {
	s := openTestStore(t)
	oldRaid(t, s) // a real fight: full XP (a kill inside ten minutes pays a quarter, T8)
	_, err := s.db.Exec(`INSERT INTO users (id, name, xp) VALUES ('a', 'a', ?), ('b', 'b', 0)`, game.LevelXP(21))
	require.NoError(t, err)
	// a is level 21 (x3 damage): just enough to kill raid boss 1, not 2.
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "b", 10), hit(2, "a", game.RaidBaseHP/2)}, ingest.Cursor{}))
	var xa, xb int64
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'a'`).Scan(&xa))
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'b'`).Scan(&xb))
	assert.Equal(t, game.LevelXP(21)+game.RaidKillXP+game.TopBonusXP, xa)
	assert.Equal(t, int64(2*(game.RaidKillXP+game.TopBonusXP)), xb, "second place, and far behind")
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
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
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

// TestRaidOutcomePays (R2): a raid boss that tires out pays by the share of
// it players took off.
func TestRaidOutcomePays(t *testing.T) {
	for _, c := range []struct {
		chars   int
		outcome game.RaidOutcome
		wall    int
	}{
		{400, game.Escaped, game.WallStart},
		{2000, game.Wounded, game.WallStart + 1},
		{3200, game.Killed, game.WallStart + game.WallPerRaid},
	} {
		t.Run(string(c.outcome), func(t *testing.T) {
			s := openTestStore(t)
			require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", c.chars)}, ingest.Cursor{}))
			var dealt int64
			require.NoError(t, s.db.QueryRow(`SELECT dmg FROM raid_dmg WHERE user = 'a'`).Scan(&dealt))
			// Worn out: the next hit (1 damage) kills it.
			require.NoError(t, s.Apply([]ingest.Hit{chatAt(2, "a", 1, t0.Add(4*time.Hour+time.Minute))}, ingest.Cursor{}))
			done := float64(dealt+1) / game.RaidBaseHP
			require.Equal(t, c.outcome, game.OutcomeOf(done), "the test's own numbers")
			var xp int64
			require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'a'`).Scan(&xp))
			assert.Equal(t, c.outcome.XP(game.RaidKillXP+game.TopBonusXP, done), xp)
			wall, err := wallOf(s.db)
			require.NoError(t, err)
			assert.Equal(t, c.wall, wall)
			ks, err := s.kills(`WHERE k.kind = 'raid'`)
			require.NoError(t, err)
			require.Len(t, ks, 1)
			assert.Equal(t, c.outcome, ks[0].Outcome)
			assert.InDelta(t, done, ks[0].Done, 1e-9)
			var weapons, total int
			require.NoError(t, s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(kind = 'weapon'), 0) FROM items WHERE user = 'a' AND source = ?`, ks[0].Boss).Scan(&total, &weapons))
			if c.outcome == game.Escaped {
				assert.Zero(t, weapons, "no weapon from a boss that got away")
				assert.Equal(t, 1, total, "one extra, nothing for the killing blow or awards")
			} else {
				assert.Equal(t, 1, weapons)
			}
		})
	}
}

// TestNextSizeInPlainBosses (R3, B2): a Mecha killed in 3 hours makes the
// next raid boss twice the size (x2.6, held to x2), where it used to make
// it x1.3.
func TestNextSizeInPlainBosses(t *testing.T) {
	s := openTestStore(t)
	_, err := s.db.Exec(`UPDATE raids SET power = 3, variant = 'mecha' WHERE idx = 0`)
	require.NoError(t, err)
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, "a", "Name a"))
	_, err = dealRaidSplit(tx, []credit{{id: "a", dmg: boss.HP}}, false, rand.New(rand.NewPCG(1, 2)), t0.Add(3*time.Hour)) // before it tires
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	power, _ := raidRow(t, s, 1)
	assert.InDelta(t, 3*game.RaidSizeMax, power, 1e-9)
}

// TestSlicesDontGrowTheNextBoss (R3): Vorpal and Thunderclap's slices of
// the raid boss are left out of the damage that sizes the next one.
func TestSlicesDontGrowTheNextBoss(t *testing.T) {
	s := openTestStore(t)
	_, err := s.db.Exec(`UPDATE raids SET power = 4 WHERE idx = 0`)
	require.NoError(t, err)
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, "a", "Name a"))
	_, err = dealRaidSplit(tx, []credit{{id: "a", dmg: boss.HP, slice: boss.HP / 2}}, false, rand.New(rand.NewPCG(1, 2)), t0.Add(3*time.Hour))
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	var slices int64
	require.NoError(t, s.db.QueryRow(`SELECT slices FROM raids WHERE idx = 0`).Scan(&slices))
	assert.Equal(t, boss.HP/2, slices)
	power, _ := raidRow(t, s, 1)
	assert.InDelta(t, 4*game.NextRaidSize(3*3600, 0.5), power, 1e-9, "half of it was a slice: sized on the other half")
	assert.Less(t, power, 4*game.NextRaidSize(3*3600, 1))
}

// TestOverheat (R4): one player takes at most a tenth of the raid boss in
// ten minutes; the rest still hits their own boss, slices cut through, and
// the window opens again after ten minutes.
func TestOverheat(t *testing.T) {
	s := openTestStore(t)
	overheatOn = true
	t.Cleanup(func() { overheatOn = false })
	limit := game.OverheatCap(game.RaidBaseHP)
	require.Equal(t, int64(500), limit)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 1500)}, ingest.Cursor{}))
	assert.Equal(t, limit, raidDealt(t, s, 0, "a"), "a tenth of it")
	assert.GreaterOrEqual(t, ladderDealt(t, s, "a"), int64(1500), "your own boss takes it all")
	var raid int64
	var special string
	require.NoError(t, s.db.QueryRow(`SELECT raid, special FROM hits WHERE user = 'a' ORDER BY id DESC LIMIT 1`).Scan(&raid, &special))
	assert.Equal(t, limit, raid, "the feed shows what got through")
	assert.Contains(t, special, "overheat")
	me := mineAt(t, s, "a", t0.Add(time.Minute))
	assert.Equal(t, HeatView{Dealt: limit, Cap: limit, Cools: t0.Unix() + game.OverheatSecs}, me.Heat)

	// Still hot five minutes on: nothing more lands.
	require.NoError(t, s.Apply([]ingest.Hit{chatAt(2, "a", 100, t0.Add(5*time.Minute))}, ingest.Cursor{}))
	assert.Equal(t, limit, raidDealt(t, s, 0, "a"))
	// Someone else isn't held back by a's heat.
	require.NoError(t, s.Apply([]ingest.Hit{chatAt(3, "b", 100, t0.Add(5*time.Minute))}, ingest.Cursor{}))
	assert.GreaterOrEqual(t, raidDealt(t, s, 0, "b"), int64(100))
	// A slice cuts through.
	tx, err := s.db.Begin()
	require.NoError(t, err)
	landed, err := dealRaidSplit(tx, []credit{{id: "a", dmg: 1000, slice: 800}}, false, rand.New(rand.NewPCG(1, 2)), t0.Add(6*time.Minute))
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	assert.Equal(t, int64(800), landed, "the slice lands; the rest is held back")
	// Ten minutes after the window opened, it opens again.
	me = mineAt(t, s, "a", t0.Add(10*time.Minute))
	assert.Zero(t, me.Heat.Dealt)
	before := raidDealt(t, s, 0, "a")
	require.NoError(t, s.Apply([]ingest.Hit{chatAt(4, "a", 100, t0.Add(10*time.Minute))}, ingest.Cursor{}))
	assert.GreaterOrEqual(t, raidDealt(t, s, 0, "a")-before, int64(100))
}

// TestOverheatRally (R4): Rally's extra counts against the heat of whoever
// it's credited to.
func TestOverheatRally(t *testing.T) {
	s := openTestStore(t)
	overheatOn = true
	t.Cleanup(func() { overheatOn = false })
	limit := game.OverheatCap(game.RaidBaseHP)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, "a", "Name a"))
	require.NoError(t, touchUser(tx, "b", "Name b"))
	// b is already hot: the whole cap used.
	_, err = dealRaidSplit(tx, []credit{{id: "b", dmg: limit}}, false, rand.New(rand.NewPCG(1, 2)), t0)
	require.NoError(t, err)
	landed, err := dealRaidSplit(tx, []credit{{id: "a", dmg: 100}, {id: "b", dmg: 50}}, false, rand.New(rand.NewPCG(1, 3)), t0.Add(time.Minute))
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	assert.Equal(t, int64(100), landed, "b's share is held back, a's lands")
	assert.Equal(t, limit, raidDealt(t, s, 0, "b"))
}

// TestVampireThroughOverheat (21 Dec 2026, the user): a hit Overheat holds
// back from the raid boss still heals.
func TestVampireThroughOverheat(t *testing.T) {
	s := openTestStore(t)
	overheatOn = true
	t.Cleanup(func() { overheatOn = false })
	wearNew(t, s, "a", weapon(0, true, "vampire", "vampire", "vampire", "vampire"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 600)}, ingest.Cursor{})) // overheated
	require.NoError(t, setHP(s.db, "a", 1, t0))
	require.NoError(t, s.Apply([]ingest.Hit{chatAt(2, "a", 250, t0.Add(time.Minute))}, ingest.Cursor{}))
	var raid int64
	require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits WHERE user = 'a' ORDER BY id DESC LIMIT 1`).Scan(&raid))
	require.Zero(t, raid, "nothing got through")
	v, err := loadVitals(s.db, "a", t0.Add(time.Minute))
	require.NoError(t, err)
	assert.Greater(t, float64(v.hp), 20.0, "but it healed (regen alone is under 1)")
}

func TestRaidKillSharesLoot(t *testing.T) {
	s := openTestStore(t)
	// 5,000 HP: a and b take it down together, c never hits it.
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 3000), hit(2, "b", 3000)}, ingest.Cursor{}))
	require.NoError(t, s.TouchUser("c", "Name c"))

	st, err := s.State("", t0)
	require.NoError(t, err)
	assert.Equal(t, 1, st.Raid.Idx, "the next raid boss is up")
	assert.True(t, strings.HasSuffix(st.Raid.Name, "Raid boss 2"), st.Raid.Name) // perhaps a variant
	assert.Zero(t, st.Raid.Dmg, "damage past the kill is lost (T6)")

	ann, err := s.Announcements(0)
	require.NoError(t, err)
	var raid *KillView
	for i := range ann {
		if ann[i].Kind == "raid" {
			raid = &ann[i]
		}
	}
	require.NotNil(t, raid)
	assert.Equal(t, "Raid boss 1", raid.Boss)
	require.Len(t, raid.Top, 2)
	assert.Equal(t, int64(game.RaidBaseHP), raid.Top[0].Dmg+raid.Top[1].Dmg)
	names := map[string]bool{}
	for _, d := range raid.Drops {
		names[d.Name] = true
	}
	assert.Equal(t, map[string]bool{"Name a": true, "Name b": true}, names)

	c, err := s.State("c", t0)
	require.NoError(t, err)
	assert.Empty(t, c.Me.Items)

	later, err := s.Announcements(ann[len(ann)-1].ID)
	require.NoError(t, err)
	assert.Empty(t, later)
}

func TestVariantsSpawnAndAreAnnounced(t *testing.T) {
	s := openTestStore(t)
	var hits []ingest.Hit
	for i := 1; i <= 300; i++ {
		h := hit(uint64(i), fmt.Sprint("p", i%3), 2000)
		h.At = t0.Add(time.Duration(i) * 4 * time.Hour) // time to heal between
		hits = append(hits, h)
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))

	var raidVariants, ladderVariants int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM raids WHERE variant != ''`).Scan(&raidVariants))
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM kills WHERE kind = 'ladder' AND boss LIKE '%-%'`).Scan(&ladderVariants))
	assert.Positive(t, raidVariants)
	assert.Positive(t, ladderVariants)

	all, err := s.kills(`WHERE k.announce = 1 ORDER BY k.id`)
	require.NoError(t, err)
	for _, k := range all {
		if k.Kind != "ladder" {
			continue
		}
		var notable bool
		for _, d := range k.Drops {
			notable = notable || d.Notable
		}
		assert.Fail(t, "ladder kills aren't announced", "%s (notable drop: %v)", k.Boss, notable)
	}

	// The raid boss in the state carries its variant and name.
	st, err := s.State("", t0)
	require.NoError(t, err)
	var v string
	var power float64
	require.NoError(t, s.db.QueryRow(`SELECT variant, power FROM raids WHERE ended IS NULL`).Scan(&v, &power))
	assert.Equal(t, game.Variant(v), st.Raid.Variant)
	assert.Equal(t, game.Raid(st.Raid.Idx).With(game.Variant(v)).Scaled(power).HP, st.Raid.HP)
}

func TestRaidScalesWithLevels(t *testing.T) {
	s := openTestStore(t)
	// a kills raid boss 1 alone inside an hour, so raid boss 2 spawns
	// game.RaidSizeMax times its size, and a gets the top-hitter XP.
	_, err := s.db.Exec(`INSERT INTO users (id, name, xp) VALUES ('a', 'a', ?)`, game.LevelXP(11))
	require.NoError(t, err)
	w := weapon(0, false)
	w.Weapon.Tier = 20
	_, err = s.Use("a", give(t, s, "a", w), t0)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 2000)}, ingest.Cursor{}))
	idx, _, b, err := currentRaid(s.db)
	require.NoError(t, err)
	require.Equal(t, 1, idx)
	var v game.Variant
	require.NoError(t, s.db.QueryRow(`SELECT variant FROM raids WHERE idx = 1`).Scan(&v))
	want := game.Raid(1).With(v).Scaled(game.RaidSizeMax).HP
	assert.Equal(t, want, b.HP)

	// The kill post shows the scaled boss too.
	ann, err := s.Announcements(0)
	require.NoError(t, err)
	for _, k := range ann {
		if k.Kind == "raid" {
			require.NotNil(t, k.Next)
			assert.Equal(t, want, k.Next.HP)
		}
	}
	var xp int64
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'a'`).Scan(&xp))
	assert.Equal(t, game.LevelXP(11)+game.KillXP(0, 11, 11, true), xp)
}

// TestRaidKillXP: everyone who hit the raid boss gets the same XP, the top
// three by damage a bonus; damage itself gives none.
func TestRaidKillXP(t *testing.T) {
	s := openTestStore(t)
	oldRaid(t, s) // a real fight: full XP (a kill inside ten minutes pays a quarter, T8)
	hp := game.Raid(0).HP
	hits := []ingest.Hit{hit(1, "a", 10), hit(2, "b", 20), hit(3, "c", 30), hit(4, "d", 40)}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
	xp := func(u string) int64 {
		var n int64
		require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = ?`, u).Scan(&n))
		return n
	}
	assert.Zero(t, xp("a"), "no kill yet, no XP")
	require.NoError(t, s.Apply([]ingest.Hit{hit(5, "e", int(hp))}, ingest.Cursor{}))
	top := int64(game.RaidKillXP + game.TopBonusXP)
	assert.Equal(t, top, xp("e"))
	assert.Equal(t, top, xp("d"))
	assert.Equal(t, top, xp("c"))
	assert.Equal(t, int64(game.RaidKillXP), xp("b"))
	assert.Equal(t, int64(game.RaidKillXP), xp("a"))
}

// TestArenaSizesTheNext: an Arena boss has a quarter of the hit points, and one
// killed on time leaves the next as big as any other kill would.
func TestArenaSizesTheNext(t *testing.T) {
	s := openTestStore(t)
	_, err := s.db.Exec(`UPDATE raids SET power = 40, mutator = ? WHERE idx = 0`, game.Arena)
	require.NoError(t, err)
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	assert.EqualValues(t, 40*game.RaidBaseHP/4, boss.HP)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, "a", "Name a"))
	_, err = dealRaidSplit(tx, []credit{{id: "a", dmg: boss.HP}}, false, rand.New(rand.NewPCG(1, 2)), t0.Add(3*time.Hour))
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	power, _ := raidRow(t, s, 1)
	assert.InDelta(t, 40*game.NextRaidSize(3*3600, 1), power, 1e-9)
}
