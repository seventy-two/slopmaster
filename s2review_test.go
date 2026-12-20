package main

import (
	"compress/gzip"
	"encoding/json"
	"math/rand/v2"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Season 2 review (19 Dec 2026): bugs B1-B7, tweaks T1-T11 and
// mechanics M1-M7, all signed off by the user.

// TestPoisonTicksRollTheirOwnDice (B1): two poison kills, each after the
// queue has emptied, used to roll from the same row ID (1) and drop the
// same loot. Each tick's seed now comes from its message.
func TestPoisonTicksRollTheirOwnDice(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "poisonpp"))
	seeds := map[int64]bool{}
	var drops []string
	for i := range 2 {
		at := t0.Add(time.Duration(i) * time.Hour)
		// Almost all of the boss with the message, the rest by poison.
		boss := ladderBoss(t, s, "a")
		h := hit(uint64(1000+i), "a", int(boss.HP)*2/5)
		h.At = at
		require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
		var id, seed int64
		require.NoError(t, s.db.QueryRow(`SELECT id, seed FROM poison ORDER BY id LIMIT 1`).Scan(&id, &seed))
		assert.Equal(t, int64(1), id, "the queue starts again at 1")
		assert.NotZero(t, seed)
		assert.False(t, seeds[seed], "a fresh seed")
		seeds[seed] = true
		_, err := s.ApplyPoison(at.Add(10 * time.Minute))
		require.NoError(t, err)
		var d string
		require.NoError(t, s.db.QueryRow(`SELECT drops FROM kills WHERE kind = 'ladder' ORDER BY id DESC LIMIT 1`).Scan(&d))
		drops = append(drops, d)
	}
	require.Equal(t, 3, ladderOf(t, s, "a"))
	assert.NotEqual(t, drops[0], drops[1])
}

// ladderBoss is a player's ladder boss now.
func ladderBoss(t *testing.T, s *Store, user string) game.Boss {
	t.Helper()
	p, err := loadPlayer(s.db, user)
	require.NoError(t, err)
	return p.boss()
}

// TestSwapKeepsTheBar (B2): a weapon swap (or taking the weapon off) that
// would leave the artefacts running holding more than the new bar is
// refused until they end.
func TestSwapKeepsTheBar(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy")) // a bar of 200
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
	_, err := s.Use("a", give(t, s, "a", thing("td")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("charm")), t0)
	require.NoError(t, err) // 140 held
	plain := weapon(2, false)
	plain.Weapon.Identified = true
	id := give(t, s, "a", plain)
	_, err = s.Use("a", id, t0)
	refused(t, err, "Your artefacts are holding 140 adrenaline; that weapon's bar is 100")
	_, err = s.Unequip("a", "weapon", t0)
	refused(t, err, "with no weapon the bar is 100")
	_, err = s.Use("a", id, t0.Add(61*time.Minute))
	require.NoError(t, err, "fine once they've ended")
}

// TestStateIsGzipped (B6): the page's JSON goes gzipped when the browser
// takes it; the page itself and the event stream don't.
func TestStateIsGzipped(t *testing.T) {
	srv := NewServer(&Server{Store: openTestStore(t)})
	req := httptest.NewRequest("GET", "/api/state", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code)
	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	zr, err := gzip.NewReader(rec.Body)
	require.NoError(t, err)
	var st State
	require.NoError(t, json.NewDecoder(zr).Decode(&st))
	assert.NotEmpty(t, st.Raid.Name)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
	assert.Empty(t, rec.Header().Get("Content-Encoding"), "only when asked")
	assert.True(t, json.Valid(rec.Body.Bytes()))

	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Empty(t, rec.Header().Get("Content-Encoding"))
	assert.Contains(t, rec.Body.String(), "Slopmaster")
}

// TestEndedHoldsAreCleared (B7): starting an artefact clears the player's
// holds that have ended.
func TestEndedHoldsAreCleared(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	_, err := s.Use("a", give(t, s, "a", thing("charm")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("booster")), t0.Add(2*time.Hour))
	require.NoError(t, err)
	var n int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM reserves WHERE user = 'a'`).Scan(&n))
	assert.Equal(t, 1, n, "only the Booster's")
}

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
		require.NoError(t, s.Apply([]Hit{hit(uint64(i), "a", 1)}, Cursor{}))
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

// TestShopSellsExtractors (T9).
func TestShopSellsExtractors(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	setCoins(t, s, "a", 46000)
	_, err := s.Buy("a", "extractor", t0)
	require.NoError(t, err)
	assert.True(t, bagHas(t, s, "a", "Extractor"))
	assert.Equal(t, int64(1000), coins(t, s, "a"))
}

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

// TestNoRaidOverflow (T6): the killing hit ends at the kill, and the next
// raid boss takes no damage for its first minute.
func TestNoRaidOverflow(t *testing.T) {
	s := openTestStore(t)
	raidArrival = func() int64 { return game.RaidArrivalSecs }
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 3*game.RaidBaseHP)}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	_, dmg, _, err = currentRaid(s.db)
	require.NoError(t, err)
	assert.Zero(t, dmg, "not here yet")
	var raid int64
	require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits ORDER BY id DESC LIMIT 1`).Scan(&raid))
	assert.Zero(t, raid)

	h = hit(3, "a", 100)
	h.At = t0.Add(61 * time.Second)
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	_, dmg, _, err = currentRaid(s.db)
	require.NoError(t, err)
	assert.Equal(t, int64(110), dmg, "here now (100 at level 2: a quick kill pays a quarter of the XP)")
	st, err = s.State("", h.At)
	require.NoError(t, err)
	assert.Zero(t, st.Threat.Arrives)
	assert.Equal(t, h.At.Unix()-61+game.RaidArrivalSecs+game.TireTo, st.Threat.TireTo, "counted from its arrival")
}

// oldRaid makes the raid boss up an hour old, so killing it is a real
// fight rather than a quick kill (T8).
func oldRaid(t *testing.T, s *Store) {
	t.Helper()
	_, err := s.db.Exec(`UPDATE raids SET started = ? WHERE ended IS NULL`, t0.Add(-time.Hour).Unix())
	require.NoError(t, err)
}

// TestQuickKillsPayAQuarter (T8): a raid boss dead inside ten minutes of
// arriving pays a quarter of the XP.
func TestQuickKillsPayAQuarter(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 10), hit(2, "b", game.RaidBaseHP)}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'a'`).Scan(&xa))
	assert.Equal(t, int64(game.RaidKillXP+game.TopBonusXP)*5/4, xa)
}

// TestRallyIsBookedToTheRalliers (M1): Rally's extra tenth goes under the
// names of those rallying, in equal parts; the hitter keeps their own.
func TestRallyIsBookedToTheRalliers(t *testing.T) {
	s := openTestStore(t)
	bot := hit(3, "bot", 10)
	bot.Bot = true
	require.NoError(t, s.Apply([]Hit{hit(1, "b", 10), hit(2, "c", 10), bot, hit(50, "a", 100)}, Cursor{}))
	dmg := func(u string) int64 {
		var n int64
		require.NoError(t, s.db.QueryRow(`SELECT dmg FROM raid_dmg WHERE raid = 0 AND user = ?`, u).Scan(&n))
		return n
	}
	var hitRaid int64
	require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits WHERE user = 'a'`).Scan(&hitRaid))
	assert.Equal(t, int64(120), hitRaid, "the hit is +20% as before")
	assert.Equal(t, int64(100), dmg("a"))
	// b rallied c (1), b and c rallied the bot (1 each) and a (10 each).
	assert.Equal(t, int64(10+1+1+10), dmg("b"))
	assert.Equal(t, int64(10+1+10), dmg("c"))
	assert.Equal(t, int64(10), dmg("bot"), "bots don't rally, but are rallied")
	var dealt int64
	require.NoError(t, s.db.QueryRow(`SELECT raid_dealt FROM users WHERE id = 'b'`).Scan(&dealt))
	assert.Equal(t, int64(22), dealt)
	st, err := s.State("", t0)
	require.NoError(t, err)
	assert.Equal(t, int64(10+11+12+120), st.Raid.Dmg, "the hits' totals, as before")
}

// TestRaidAwards (M2): a raid kill names First Blood, Chatterbox, Head Shot,
// Medic and Punching Bag, each an extra drop; bots win none.
func TestRaidAwards(t *testing.T) {
	assert.Empty(t, raidAwards(nil))
	got := raidAwards([]fighter{
		{id: "a", name: "A", dmg: 900, best: 500, msgs: 3, sweeps: 2},
		{id: "b", name: "B", dmg: 100, best: 600, msgs: 3, first: true, revives: 1},
	})
	assert.Equal(t, []Award{
		{AwardFirstBlood, "B", "b"}, {AwardChatterbox, "A", "a"}, {AwardHeadShot, "B", "b"},
		{AwardMedic, "B", "b"}, {AwardPunchingBag, "A", "a"},
	}, got, "ties go to the bigger damage; none for nothing")

	s := openTestStore(t)
	bot := hit(1, "bot", 10)
	bot.Bot = true
	require.NoError(t, s.Apply([]Hit{bot, hit(2, "a", 10), hit(3, "a", 10), hit(4, "a", 10), hit(5, "b", game.RaidBaseHP)}, Cursor{}))
	ks, err := s.kills(`WHERE k.kind = 'raid'`)
	require.NoError(t, err)
	require.Len(t, ks, 1)
	names := map[string]string{}
	for _, a := range ks[0].Awards {
		names[a.Award] = a.Name
	}
	assert.Equal(t, map[string]string{AwardFirstBlood: "Name a", AwardChatterbox: "Name a", AwardHeadShot: "Name b"}, names,
		"the bot hit first, but bots win nothing")
	drops := map[string]int{}
	for _, d := range ks[0].Drops {
		drops[d.Name]++
	}
	// A weapon and two to four extras each, b one more as the Finisher, plus the awards.
	assert.GreaterOrEqual(t, drops["Name a"], 1+2+2)
	assert.GreaterOrEqual(t, drops["Name b"], 1+2+1+1)
}

// TestMedicAndPunchingBag (M2): revives and the boss's attacks taken are
// counted on the raid fight, and the kill names them.
func TestMedicAndPunchingBag(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50), hit(2, "b", 50)}, Cursor{}))
	require.NoError(t, setHP(s.db, "a", 0, t0))
	give(t, s, "b", thing("medkit"))
	_, err := s.Revive("b", "a", t0)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]Hit{hit(3, "a", 600)}, Cursor{})) // past 90%: an attack on both
	var sweeps, revives int
	require.NoError(t, s.db.QueryRow(`SELECT sweeps FROM raid_dmg WHERE raid = 0 AND user = 'a'`).Scan(&sweeps))
	require.NoError(t, s.db.QueryRow(`SELECT revives FROM raid_dmg WHERE raid = 0 AND user = 'b'`).Scan(&revives))
	assert.Equal(t, 1, sweeps)
	assert.Equal(t, 1, revives)
	require.NoError(t, s.Apply([]Hit{hit(4, "a", game.RaidBaseHP)}, Cursor{}))
	ks, err := s.kills(`WHERE k.kind = 'raid'`)
	require.NoError(t, err)
	require.Len(t, ks, 1)
	names := map[string]string{}
	for _, a := range ks[0].Awards {
		names[a.Award] = a.Name
	}
	assert.Equal(t, "Name b", names[AwardMedic])
	assert.Equal(t, "Name a", names[AwardPunchingBag], "both took one; a did more damage")
}

// setMutator gives the raid boss up a mutator.
func setMutator(t *testing.T, s *Store, m game.Mutator) {
	t.Helper()
	_, err := s.db.Exec(`UPDATE raids SET mutator = ? WHERE ended IS NULL`, m)
	require.NoError(t, err)
}

// lastHit is a player's newest hit's raid and ladder damage.
func lastHit(t *testing.T, s *Store, user string) (raid, ladder int64, crit bool) {
	t.Helper()
	require.NoError(t, s.db.QueryRow(`SELECT raid, ladder, crit FROM hits WHERE user = ? AND kind = 'hit' ORDER BY id DESC LIMIT 1`, user).Scan(&raid, &ladder, &crit))
	return raid, ladder, crit
}

// TestMutators (M3): each bends the raid fight's rules, and only the raid's.
func TestMutators(t *testing.T) {
	t.Run("instagib", func(t *testing.T) {
		s := openTestStore(t)
		wearNew(t, s, "a", weapon(0, true, "poison5"))
		setMutator(t, s, game.Instagib)
		for i := range 5 {
			require.NoError(t, s.Apply([]Hit{hit(uint64(10+i), "a", 100)}, Cursor{}))
			rd, _, crit := lastHit(t, s, "a")
			assert.True(t, crit)
			assert.Equal(t, int64(200), rd, "every message crits")
		}
		var pr, pl int64
		require.NoError(t, s.db.QueryRow(`SELECT SUM(raid), SUM(ladder) FROM poison`).Scan(&pr, &pl))
		assert.Zero(t, pr, "no poison on the raid boss")
		assert.Positive(t, pl, "your own boss still takes it")
	})
	t.Run("arena", func(t *testing.T) {
		s := openTestStore(t)
		w := weapon(1, true, "damage", "damage", "damage", "damage", "damage", "damage")
		w.Weapon.Identified = true
		wearNew(t, s, "a", w)
		setMutator(t, s, game.Arena)
		require.NoError(t, s.Apply([]Hit{hit(1, "a", 100)}, Cursor{}))
		rd, ld, crit := lastHit(t, s, "a")
		require.False(t, crit)
		assert.Equal(t, int64(120), rd, "the level's +20% only")
		assert.Equal(t, int64(192), ld, "power-ups still count on your own boss (x1.2 x1.6)")
	})
	t.Run("berserk", func(t *testing.T) {
		s := openTestStore(t)
		setMutator(t, s, game.Berserk)
		require.NoError(t, s.Apply([]Hit{hit(1, "b", 10), hit(2, "a", 100)}, Cursor{}))
		rd, ld, _ := lastHit(t, s, "a")
		assert.Equal(t, int64(150+15), rd, "+50%, then b's rally")
		assert.Equal(t, int64(100), ld)
		require.NoError(t, s.Apply([]Hit{hit(3, "a", 400)}, Cursor{})) // past 90%
		assert.InDelta(t, 100-150*game.SweepShare(1, game.Normal, 10), vitalsAt(t, s, "b", t0).hp, 0.01, "attacks take half as much again")
	})
	t.Run("last man standing", func(t *testing.T) {
		s := openTestStore(t)
		require.NoError(t, s.Apply([]Hit{hit(1, "a", 10), hit(2, "b", 10)}, Cursor{}))
		setMutator(t, s, game.LastMan)
		require.NoError(t, setHP(s.db, "b", 0, t0))
		give(t, s, "a", thing("medkit"))
		_, err := s.Revive("a", "b", t0)
		refused(t, err, "Last Man Standing")
		me := mine(t, s, "a")
		for _, it := range me.Items {
			if it.Thing == "medkit" {
				assert.Equal(t, "Last Man Standing: no Medkits", it.Why)
			}
		}
		require.NoError(t, s.Apply([]Hit{hit(3, "a", game.RaidBaseHP)}, Cursor{}))
		ks, err := s.kills(`WHERE k.kind = 'raid'`)
		require.NoError(t, err)
		var standing []string
		for _, a := range ks[0].Awards {
			if a.Award == AwardLastMan {
				standing = append(standing, a.Name)
			}
		}
		assert.Equal(t, []string{"Name a"}, standing, "b was knocked out")
	})
	t.Run("sudden death", func(t *testing.T) {
		s := openTestStore(t)
		setMutator(t, s, game.SuddenDeath)
		st, err := s.State("", t0)
		require.NoError(t, err)
		assert.Equal(t, int64(game.RaidBaseHP*3/2), st.Raid.HP)
		assert.Equal(t, "Sudden Death", st.Raid.MutatorName)
		assert.Equal(t, t0.Unix()+game.SuddenDeathTire, st.Threat.TireFrom)
		st, err = s.State("", t0.Add(3*time.Hour))
		require.NoError(t, err)
		assert.Equal(t, int64(game.RaidBaseHP*3/2/2), st.Raid.HP, "half tired by 3 hours")
	})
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
	require.NoError(t, s.Apply([]Hit{hit(1, "a", game.RaidBaseHP)}, Cursor{}))
	st, err := s.State("", t0)
	require.NoError(t, err)
	assert.Equal(t, game.Berserk, st.Raid.Mutator)
	ks, err := s.kills(`WHERE k.kind = 'raid'`)
	require.NoError(t, err)
	assert.Equal(t, game.Berserk, ks[0].Next.Mutator)
}

// TestGoldKitRetunes (M4): a Gold Upgrade Kit on a Weapon of Power adds 10
// tiers, never past the boss you're on.
func TestGoldKitRetunes(t *testing.T) {
	assert.Equal(t, 15, game.Retune(5, 30))
	assert.Equal(t, 12, game.Retune(5, 12))
	assert.Equal(t, 20, game.Retune(20, 12), "never lower")
	assert.Equal(t, 11, game.Retune(0, 40), "pre-tier counts as 1")

	s := openTestStore(t)
	w := weapon(1, true)
	w.Weapon.Tier = 3
	wearNew(t, s, "a", w)
	_, err := s.db.Exec(`UPDATE users SET ladder = 7 WHERE id = 'a'`) // on boss 8
	require.NoError(t, err)
	gold := give(t, s, "a", thing("gold"))
	msg, err := s.Use("a", gold, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "from tier 3 to tier 8")
	gold = give(t, s, "a", thing("gold"))
	assert.Equal(t, "Your weapon's tier is already your boss's", find(mine(t, s, "a"), gold).Why)
	_, err = s.Use("a", gold, t0)
	refused(t, err, "as high as the boss")
}

// TestForge (M5): five of a power-up and 500 slopcoin, or ten and 2,000,
// make one power-up from a rich chest's odds.
func TestForge(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 10)}, Cursor{}))
	for range 12 {
		give(t, s, "a", thing("damage"))
	}
	give(t, s, "a", thing("crit"))
	_, err := s.Forge("a", "damage", 0, t0)
	refused(t, err, "costs 500")
	setCoins(t, s, "a", 2600)
	_, err = s.Forge("a", "crit", 0, t0)
	refused(t, err, "you have 1")
	_, err = s.Forge("a", "medkit", 0, t0)
	refused(t, err, "Only power-ups")
	msg, err := s.Forge("a", "damage", 1, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "The Forge melts 10 Damage into a")
	assert.Equal(t, int64(600), coins(t, s, "a"))
	_, err = s.Forge("a", "damage", 0, t0)
	refused(t, err, "you have 2")
	n := 0
	for _, it := range mine(t, s, "a").Items {
		if it.Kind == game.KindPowerUp {
			n++
		}
	}
	assert.Equal(t, 2+1+1, n, "two Damage, the Crit and the new one")

	// The Epic odds make rare power-ups much likelier than a drop.
	r := rand.New(rand.NewPCG(3, 4))
	mega := 0
	for range 10000 {
		if game.Forge(r, game.ForgeRecipes[1]).Thing == "megavorpal" {
			mega++
		}
	}
	assert.InDelta(t, 200, mega, 60, "about 2%")
}

// TestDailyJobs (M6): three jobs a day from the date, two your own and one
// for everyone; finishing one pays once, and the group job pays everyone
// who helped, bots excepted.
func TestDailyJobs(t *testing.T) {
	jobs := game.DailyJobs(dealDay(t0)) // 9 Dec 2026
	require.Len(t, jobs, 3)
	assert.Equal(t, game.DailyJobs(dealDay(t0)), jobs, "the same all day")
	assert.False(t, jobs[0].Group || jobs[1].Group)
	assert.True(t, jobs[2].Group)
	require.Equal(t, game.JobRaidMsgs, jobs[0].Kind)
	assert.Equal(t, "Hit the raid boss with 15 messages", jobs[0].Text)
	assert.Equal(t, []string{"crate7"}, jobs[0].Reward.Things)
	assert.Equal(t, "a Legendary Crate, an Artefact Chest and a Red Key", jobs[2].Reward.Text)

	s := openTestStore(t)
	dailyJobs = game.DailyJobs
	var hs []Hit
	for i := range 16 {
		hs = append(hs, hit(uint64(10+i), "a", 20))
	}
	require.NoError(t, s.Apply(hs, Cursor{}))
	assert.True(t, bagHas(t, s, "a", "Ancient Crate"), "paid at 15")
	assert.Zero(t, coins(t, s, "a"))
	me := mine(t, s, "a")
	require.Len(t, me.Jobs, 3)
	assert.Equal(t, 16, me.Jobs[0].Have)
	assert.True(t, me.Jobs[0].Paid)

	// The group job (30 crits on the raid boss today).
	require.Equal(t, game.JobRaidCrits, jobs[2].Kind)
	bot := hit(99, "bot", 10)
	bot.Bot = true
	require.NoError(t, s.Apply([]Hit{hit(100, "b", 10), bot}, Cursor{}))
	tx, err := s.db.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE jobs SET n = 0 WHERE job = 2`) // whatever crits the messages rolled
	require.NoError(t, err)
	require.NoError(t, jobDone(tx, "b", game.JobRaidCrits, 1, t0))
	require.NoError(t, jobDone(tx, "bot", game.JobRaidCrits, 5, t0))
	require.NoError(t, jobDone(tx, "a", game.JobRaidCrits, 28, t0))
	require.NoError(t, tx.Commit())
	assert.False(t, bagHas(t, s, "b", "Artefact Chest"), "not done yet: 29")
	tx, err = s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, jobDone(tx, "b", game.JobRaidCrits, 1, t0))
	require.NoError(t, tx.Commit())
	assert.True(t, bagHas(t, s, "a", "Artefact Chest") && bagHas(t, s, "a", "Red Key") && bagHas(t, s, "a", "Legendary Crate"))
	assert.True(t, bagHas(t, s, "b", "Artefact Chest"), "everyone who helped")
	assert.False(t, bagHas(t, s, "bot", "Artefact Chest"), "bots don't take jobs")
	st, err := s.State("b", t0)
	require.NoError(t, err)
	assert.Equal(t, 30, st.Me.Jobs[2].Total)
	assert.Equal(t, 2, st.Me.Jobs[2].Have)
	assert.True(t, st.Me.Jobs[2].Paid)
}

// ledgerOf is a player's ledger totals.
func ledgerOf(t *testing.T, s *Store, user string) map[string]int64 {
	t.Helper()
	rows, err := s.db.Query(`SELECT key, SUM(n) FROM ledger WHERE user = ? GROUP BY key`, user)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var k string
		var n int64
		require.NoError(t, rows.Scan(&k, &n))
		out[k] = n
	}
	return out
}

// TestLedger (M7): damage by source, messages, artefacts, slopcoin and
// buys add up for each player and day, and Help shows the server's.
func TestLedger(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "poison5"))
	require.NoError(t, s.Apply([]Hit{hit(1, "b", 50), hit(2, "a", 100)}, Cursor{}))
	_, err := s.ApplyPoison(t0.Add(time.Hour))
	require.NoError(t, err)
	l := ledgerOf(t, s, "a")
	rd, ld, _ := lastHit(t, s, "a")
	assert.Equal(t, int64(1), l["msgs"])
	assert.Equal(t, int64(10), l["raid:rally"], "b's rally")
	assert.Equal(t, rd-10, l["raid:direct"]+l["raid:crit"])
	assert.Equal(t, ld, l["ladder:direct"]+l["ladder:crit"])
	assert.Positive(t, l["raid:poison"])
	assert.Positive(t, l["ladder:poison"])

	setCoins(t, s, "a", game.Price("medkit"))
	_, err = s.Buy("a", "medkit", t0)
	require.NoError(t, err)
	l = ledgerOf(t, s, "a")
	assert.Equal(t, game.Price("medkit"), l["coins:spent"])
	assert.Equal(t, int64(1), l["buy:medkit"])

	sec, err := s.SeasonHelp()
	require.NoError(t, err)
	b, _ := json.Marshal(sec)
	assert.Contains(t, string(b), "The ledger")
	assert.Contains(t, string(b), "Medkit ×1")
	assert.Contains(t, string(b), "Poison")
}

func TestShortNumbers(t *testing.T) {
	assert.Equal(t, "9,999", short(9999))
	assert.Equal(t, "40k", short(40000))
	assert.Equal(t, "800k", short(800000))
	assert.Equal(t, "1.2M", short(1200000))
	assert.Equal(t, "3.1Q", short(3.1e15))
}
