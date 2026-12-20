package main

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Season 2's rules (17 Dec 2026, the user's sign-off of S1-S14).

func eventsOfKind(t *testing.T, s *Store, kind string) []EventView {
	t.Helper()
	var out []EventView
	for _, e := range eventsOf(t, s) {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func raidRow(t *testing.T, s *Store, idx int) (power float64, ended bool) {
	t.Helper()
	var e *int64
	require.NoError(t, s.db.QueryRow(`SELECT power, ended FROM raids WHERE idx = ?`, idx).Scan(&power, &e))
	return power, e != nil
}

// TestOneSweepAHit (S3): a hit that crosses three thresholds sets off one
// attack, at the deepest.
func TestOneSweepAHit(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 10), hit(2, "b", 10)}, Cursor{}))
	require.Empty(t, eventsOfKind(t, s, "attack"))
	require.NoError(t, s.Apply([]Hit{hit(3, "a", 1600)}, Cursor{})) // to ~32%: three thresholds
	es := eventsOfKind(t, s, "attack")
	require.Len(t, es, 1)
	assert.Contains(t, es[0].Text, "at 70%")
	assert.InDelta(t, 100-100*game.SweepShare(3, game.Normal, 10), vitalsAt(t, s, "b", t0).hp, 0.01)
}

// TestRaidBossTires (S4): from 3 hours old it loses HP evenly; at 4 hours
// the next hit of any size kills it, and its successor doesn't grow.
func TestRaidBossTires(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 200)}, Cursor{}))
	st, err := s.State("", t0.Add(3*time.Hour+30*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, int64(game.RaidBaseHP/2), st.Raid.HP, "half tired")
	assert.Equal(t, t0.Unix()+game.TireTo, st.Threat.TireTo)

	h := hit(2, "b", 1)
	h.At = t0.Add(4 * time.Hour)
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	power, _ := raidRow(t, s, 1)
	assert.InDelta(t, game.NextRaidSize(2*3600+30*60, 1), power, 1e-9)

	// The next, killed at 3 hours (before it tires), grows 1.1 x 3.5 / 3.
	var started int64
	require.NoError(t, s.db.QueryRow(`SELECT started FROM raids WHERE idx = 1`).Scan(&started))
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	h = hit(2, "a", int(boss.HP))
	h.At = time.Unix(started+3*3600, 0)
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	power2, ended := raidRow(t, s, 1)
	require.True(t, ended)
	next, _ := raidRow(t, s, 2)
	assert.InDelta(t, power2*game.RaidOnTarget*3.5/3, next, 1e-9, "beaten near the target: it grows a little")
}

// TestRally (S6): others in the fight raise your raid damage by a tenth
// each; bots don't count.
func TestRally(t *testing.T) {
	alone := openTestStore(t)
	require.NoError(t, alone.Apply([]Hit{hit(50, "a", 100)}, Cursor{}))

	together := openTestStore(t)
	bot := hit(3, "bot", 10)
	bot.Bot = true
	require.NoError(t, together.Apply([]Hit{hit(1, "b", 10), hit(2, "c", 10), bot, hit(50, "a", 100)}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{hit(1, "b", 10), hit(2, "a", game.RaidBaseHP/2)}, Cursor{}))
	var xa, xb int64
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'a'`).Scan(&xa))
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'b'`).Scan(&xb))
	assert.Equal(t, game.LevelXP(21)+game.RaidKillXP+game.TopBonusXP, xa)
	assert.Equal(t, int64(2*(game.RaidKillXP+game.TopBonusXP)), xb, "second place, and far behind")
}

// TestCratesUseLadderLuck (S9): a crate opened far up the ladder rolls
// better than one opened at the start.
func TestCratesUseLadderLuck(t *testing.T) {
	avg := func(luck float64) float64 {
		r := rand.New(rand.NewPCG(9, 9))
		total := 0
		for range 3000 {
			total += int(game.OpenChest(r, "crate", 1, luck)[0].Rarity)
		}
		return float64(total) / 3000
	}
	low, high := avg(0), avg(game.LadderLuck(99))
	assert.Greater(t, high, low+1, "boss 100's crate is a rarity or more better on average")
	assert.Equal(t, avg(0), avg(game.CrateLuck), "luck below CrateLuck counts as CrateLuck")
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
	require.NoError(t, s.Apply([]Hit{hit(1, "a", game.RaidBaseHP)}, Cursor{}))
	assert.Equal(t, 16, ladderOf(t, s, "p"), "boss 15 died to the damage already on it")
	st, err := s.State("", t0)
	require.NoError(t, err)
	assert.Equal(t, game.Wall(1), st.Threat.Wall)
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
		require.NoError(t, s.Apply([]Hit{hit(uint64(i), "a", 1)}, Cursor{}))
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

// TestSoftened (S13): characters past 120 count a quarter.
func TestSoftened(t *testing.T) {
	assert.Equal(t, 50, Softened(50))
	assert.Equal(t, 120, Softened(120))
	assert.Equal(t, 145, Softened(220))
	assert.Equal(t, 165, Softened(MaxMessageChars))
	h, ok := (&Ingester{GuildID: guild}).parse([]byte(line(1, "a", prose(220), nil)))
	require.True(t, ok)
	assert.Equal(t, 145, h.Chars)
}

// TestNewSeason (S11): a new season keeps players' names, joined and bot
// flags, sessions, pets and the log position, and records the old table.
func TestNewSeason(t *testing.T) {
	dir := t.TempDir()
	old := openTestStore(t)
	bot := hit(2, "bot", 10)
	bot.Bot = true
	require.NoError(t, old.Apply([]Hit{hit(1, "a", 3000), bot}, Cursor{Offset: 99, LastID: 2}))
	give(t, old, "a", game.Item{Kind: game.KindPet, Rarity: game.Ultimate, Thing: "alpha", Label: "Alpha's pet"})
	_, err := old.db.Exec(`INSERT INTO sessions (hash, user, expires) VALUES ('h1', 'a', ?), ('h0', 'a', 1)`, time.Now().Add(time.Hour).Unix())
	require.NoError(t, err)
	oldPath := filepath.Join(dir, "old.db")
	_, err = old.db.Exec(`VACUUM INTO ?`, oldPath)
	require.NoError(t, err)

	newPath := filepath.Join(dir, "new.db")
	n, err := NewSeason(oldPath, newPath, t0)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	s, err := OpenStore(newPath)
	require.NoError(t, err)
	defer s.Close()

	cur, ok, err := s.Cursor()
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, Cursor{Offset: 99, LastID: 2}, cur, "old chat isn't counted again")
	var joined, isBot, welcomed, ladder int
	var dealt int64
	require.NoError(t, s.db.QueryRow(`SELECT joined, welcomed, ladder, raid_dealt FROM users WHERE id = 'a'`).Scan(&joined, &welcomed, &ladder, &dealt))
	assert.Equal(t, 1, joined)
	assert.Zero(t, welcomed, "a Welcome Pack with the first message")
	assert.Zero(t, ladder)
	assert.Zero(t, dealt)
	require.NoError(t, s.db.QueryRow(`SELECT bot FROM users WHERE id = 'bot'`).Scan(&isBot))
	assert.Equal(t, 1, isBot)
	var sessions, items, pets int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&sessions))
	assert.Equal(t, 1, sessions, "live sessions only")
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*), SUM(kind = 'pet') FROM items`).Scan(&items, &pets))
	assert.Equal(t, 1, items, "the pet and nothing else")
	assert.Equal(t, 1, pets)

	sec, err := s.SeasonHelp()
	require.NoError(t, err)
	var text []string
	for _, b := range sec.Blocks {
		text = append(text, b.Text)
		for _, r := range b.Rows {
			text = append(text, strings.Join(r, " "))
		}
	}
	all := strings.Join(text, "\n")
	assert.Contains(t, all, fmt.Sprintf("Season %d.", game.Season))
	assert.Contains(t, all, fmt.Sprintf("Season %d ended on 9 December 2026: 0 raid bosses killed", game.Season-1))
	assert.Contains(t, all, "Name a")
	_, err = NewSeason(oldPath, newPath, t0)
	assert.Error(t, err, "never over an existing database")
}
