package main

import (
	"database/sql"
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

// chatAt is a person's message at a moment.
func chatAt(id uint64, user string, chars int, at time.Time) Hit {
	h := hit(id, user, chars)
	h.At = at
	return h
}

// TestChatClock (R1): a raid boss ages only while people chat; a gap
// between their messages counts ten minutes at most, and bots and voice
// don't move it.
func TestChatClock(t *testing.T) {
	s := openTestStore(t)
	chatTime = true
	t.Cleanup(func() { chatTime = false })
	at := t0
	id := uint64(1)
	say := func(gap time.Duration, h Hit) {
		at = at.Add(gap)
		h.MsgID, h.At = id, at
		id++
		require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	}
	say(5*time.Minute, hit(0, "a", 1))
	age, err := raidAge(s.db, 0, at)
	require.NoError(t, err)
	assert.Equal(t, int64(300), age)
	// A night off counts ten minutes.
	say(8*time.Hour, hit(0, "a", 1))
	age, err = raidAge(s.db, 0, at)
	require.NoError(t, err)
	assert.Equal(t, int64(900), age)
	// Between messages it runs on for up to ten minutes, then stops.
	age, err = raidAge(s.db, 0, at.Add(3*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, int64(900+180), age)
	age, err = raidAge(s.db, 0, at.Add(5*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(1500), age)
	// A bot or a voice tick doesn't wind it.
	bot := hit(0, "bot", 1)
	bot.Bot = true
	say(2*time.Hour, bot)
	voice := hit(0, "v", 60)
	voice.Voice = true
	say(time.Hour, voice)
	age, err = raidAge(s.db, 0, at)
	require.NoError(t, err)
	assert.Equal(t, int64(1500), age)

	// Busy chat brings it to 3 h 30 m of chat time: halfway through tiring.
	for range 38 { // the first adds nothing (the clock had stopped at 1,500), then 5 minutes each
		say(5*time.Minute, hit(0, "b", 1))
	}
	_, _, boss, err := raidAt(s.db, at)
	require.NoError(t, err)
	assert.Equal(t, int64(game.RaidBaseHP/2), boss.HP, "half its HP gone to tiring")

	// The page projects the tiring times from the chat clock and says when
	// it stops.
	st, err := s.State("", at)
	require.NoError(t, err)
	assert.Equal(t, at.Unix()+game.ChatGapSecs, st.Threat.ClockStops)
	assert.Equal(t, at.Unix(), st.Threat.At)
	age, err = raidAge(s.db, 0, at)
	require.NoError(t, err)
	assert.Equal(t, at.Unix()+game.TireTo-age, st.Threat.TireTo)
}

// TestChatClockNextBoss (R1): the next raid boss's age starts from the
// chat clock at the kill, plus the minute it takes to arrive.
func TestChatClockNextBoss(t *testing.T) {
	s := openTestStore(t)
	chatTime = true
	t.Cleanup(func() { chatTime = false })
	raidArrival = func() int64 { return game.RaidArrivalSecs }
	t.Cleanup(func() { raidArrival = func() int64 { return 0 } })
	require.NoError(t, s.Apply([]Hit{chatAt(1, "a", 1, t0.Add(10*time.Hour))}, Cursor{}))
	clock, _, err := chatClock(s.db, t0.Add(10*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, t0.Unix()+game.ChatGapSecs, clock)
	killRaidNow(t, s, "b") // at t0, but the clock has moved on
	var clockStart int64
	require.NoError(t, s.db.QueryRow(`SELECT clock_start FROM raids WHERE idx = 1`).Scan(&clockStart))
	assert.Equal(t, t0.Unix()+game.ChatGapSecs+game.RaidArrivalSecs, clockStart)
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
			require.NoError(t, s.Apply([]Hit{hit(1, "a", c.chars)}, Cursor{}))
			var dealt int64
			require.NoError(t, s.db.QueryRow(`SELECT dmg FROM raid_dmg WHERE user = 'a'`).Scan(&dealt))
			// Worn out: the next hit (1 damage) kills it.
			require.NoError(t, s.Apply([]Hit{chatAt(2, "a", 1, t0.Add(4*time.Hour+time.Minute))}, Cursor{}))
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

// raidDealt is a player's damage on raid boss idx.
func raidDealt(t *testing.T, s *Store, idx int, user string) int64 {
	t.Helper()
	var n int64
	err := s.db.QueryRow(`SELECT dmg FROM raid_dmg WHERE raid = ? AND user = ?`, idx, user).Scan(&n)
	if err == sql.ErrNoRows {
		return 0
	}
	require.NoError(t, err)
	return n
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
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 1500)}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{chatAt(2, "a", 100, t0.Add(5*time.Minute))}, Cursor{}))
	assert.Equal(t, limit, raidDealt(t, s, 0, "a"))
	// Someone else isn't held back by a's heat.
	require.NoError(t, s.Apply([]Hit{chatAt(3, "b", 100, t0.Add(5*time.Minute))}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{chatAt(4, "a", 100, t0.Add(10*time.Minute))}, Cursor{}))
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

// TestMinimumHit (R5): a person's message does at least 1/20,000 of the raid
// boss's full hit points a character, however weak their gun; a bot's
// doesn't, and a strong gun is unchanged.
func TestMinimumHit(t *testing.T) {
	s := openTestStore(t)
	_, err := s.db.Exec(`UPDATE raids SET power = 1000 WHERE idx = 0`) // 5 million HP
	require.NoError(t, err)
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	assert.Equal(t, int64(7500), game.MinRaidHit(boss.HP, 30))
	bot := hit(2, "bot", 30)
	bot.Bot = true
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 30)}, Cursor{}))
	assert.Equal(t, int64(7500), raidDealt(t, s, 0, "a"), "0.15% of the boss")
	require.NoError(t, s.Apply([]Hit{bot}, Cursor{}))
	assert.Less(t, raidDealt(t, s, 0, "bot"), int64(7500), "bots hit as their guns do")
	assert.Less(t, ladderDealt(t, s, "a"), int64(7500), "your own boss takes your gun's damage")
}

// TestArtefactForge (R10): five of one artefact and 500 slopcoin make one
// artefact on the Rare Artefact Chest's odds, ten and 2,000 on the Epic's.
func TestArtefactForge(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 10)}, Cursor{}))
	for range 7 {
		give(t, s, "a", thing("dd"))
	}
	setCoins(t, s, "a", 600)
	_, err := s.Forge("a", "dd", 1, t0)
	refused(t, err, "takes 10 Double Damage; you have 7")
	msg, err := s.Forge("a", "dd", 0, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "The Forge melts 5 Double Damage into a")
	assert.Equal(t, int64(100), coins(t, s, "a"))
	arts := 0
	for _, it := range mine(t, s, "a").Items {
		if it.Kind == game.KindArtefact {
			arts++
		}
	}
	assert.Equal(t, 3, arts, "two Double Damage left and the new one")
	assert.Equal(t, int64(1), ledgerN(t, s, "a", "forge"))
	_, err = s.Forge("a", "medkit", 0, t0)
	refused(t, err, "Only power-ups and artefacts")

	st, err := s.State("a", t0)
	require.NoError(t, err)
	require.Len(t, st.ForgeArt, 2)
	assert.Equal(t, "Rare Artefact Chest", st.ForgeArt[0].Name)
	assert.Equal(t, 10, st.ForgeArt[1].Melt)
	assert.Greater(t, st.ForgeArt[0].Rare, st.ForgeArt[0].RareBase)
	assert.Greater(t, st.ForgeArt[1].Rare, st.ForgeArt[0].Rare)

	// The Epic recipe's odds favour the rare ones.
	r := rand.New(rand.NewPCG(5, 6))
	rare := 0
	for range 10000 {
		if game.RareArtefact(game.ForgeArtefact(r, game.ArtefactForgeRecipes[1]).Thing) {
			rare++
		}
	}
	assert.InDelta(t, 10000*st.ForgeArt[1].Rare, rare, 250)
}

// TestMidasCharmPaysACharacter (R12): the Midas Charm pays a slopcoin for
// every character.
func TestMidasCharmPaysACharacter(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	require.NoError(t, startEffect(s.db, "a", game.EffectMidas, t0))
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 57)}, Cursor{}))
	assert.Equal(t, int64(57), coins(t, s, "a"))
}

// TestTauntHalvesAttacks (R12): attacks land on the Taunt's holder alone, at
// half strength.
func TestTauntHalvesAttacks(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50), hit(2, "b", 50)}, Cursor{}))
	require.NoError(t, startEffect(s.db, "a", game.EffectTaunt, t0))
	tx, err := s.db.Begin()
	require.NoError(t, err)
	_, _, boss, err := currentRaid(tx)
	require.NoError(t, err)
	require.NoError(t, bossAttack(tx, 0, boss, 1, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	a := vitalsAt(t, s, "a", t0)
	full := game.SweepShare(1, boss.Variant, sweepKills(0))
	assert.InDelta(t, float64(a.max)*(1-full*game.TauntShare), a.hp, 1e-9, "half the attack")
	assert.InDelta(t, 100, vitalsAt(t, s, "b", t0).hp, 1e-9, "b is spared")
}
