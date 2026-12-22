package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/help"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewSeason (S11): a new season keeps players' names, joined and bot
// flags, sessions, pets and the log position, and records the old table.
func TestNewSeason(t *testing.T) {
	dir := t.TempDir()
	old := openTestStore(t)
	bot := hit(2, "bot", 10)
	bot.Bot = true
	require.NoError(t, old.Apply([]ingest.Hit{hit(1, "a", 3000), bot}, ingest.Cursor{Offset: 99, LastID: 2}))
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
	assert.Equal(t, ingest.Cursor{Offset: 99, LastID: 2}, cur, "old chat isn't counted again")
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
	assert.Contains(t, all, fmt.Sprintf("Season %d ended on 9 December 2026: 0 raid bosses fought", game.Season-1))
	assert.Contains(t, all, "Name a")
	_, err = NewSeason(oldPath, newPath, t0)
	assert.Error(t, err, "never over an existing database")
}

// The Season 3 balance changes (20 Dec 2026, the user's picks from the
// Season 3 proposal): R1-R5, R8, R10-R12 and bugs B1, B3, B5-B7.

// TestNewSeasonKeepsOlderSeasons (B1): the hall the old database already had
// (Season 1's table, in Season 2's database) comes across with the season
// just ended, so every past season stays on the Season tab.
func TestNewSeasonKeepsOlderSeasons(t *testing.T) {
	dir := t.TempDir()
	old := openTestStore(t)
	require.NoError(t, old.Apply([]ingest.Hit{hit(1, "a", 30)}, ingest.Cursor{}))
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

func TestCastMetAndKills(t *testing.T) {
	s3Roster(t, `{"id":"rei","name":"Rei","title":"The Steel Shogun","colour":"#e0344a"},{"id":"yuki","name":"Yuki"},{"id":"mimi","name":"Mimi"},{"id":"luna","name":"Luna"}`)
	s := openTestStore(t)
	// Boss 1 on the ladder has 200 HP: a long message kills it.
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 250)}, ingest.Cursor{}))
	cast, err := s.Cast("a", t0)
	require.NoError(t, err)
	require.Len(t, cast, 4)
	assert.Equal(t, "The Steel Shogun", cast[0].Title)
	byID := map[string]CastView{}
	for _, c := range cast {
		byID[c.ID] = c
	}
	first, now, raid := game.Ladder(0, 0).ID, game.Ladder(1, 0).ID, game.Raid(0).ID
	assert.True(t, byID[first].Met)
	assert.True(t, byID[now].Met, "the boss they're on")
	assert.True(t, byID[raid].Met, "the raid boss they hit")
	assert.Equal(t, 1, byID[first].Kills, "one ladder kill")
	met := 0
	for _, c := range cast {
		if c.Met {
			met++
			assert.Zero(t, c.Next)
		} else {
			assert.Greater(t, c.Next, 2, "where they'll meet her")
			assert.Equal(t, c.ID, game.Ladder(c.Next-1, 0).ID)
		}
	}
	assert.Less(t, met, 4)

	guest, err := s.Cast("", t0)
	require.NoError(t, err)
	for _, c := range guest {
		assert.Zero(t, c.Kills, "no kills logged out")
		assert.Zero(t, c.Next)
	}
}

func TestSeasonData(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 100), hit(2, "b", 50)}, ingest.Cursor{}))
	sv, err := s.SeasonData("a", t0)
	require.NoError(t, err)
	assert.Equal(t, game.Season, sv.Season)
	require.Len(t, sv.Board, 2)
	for _, r := range sv.Board {
		assert.Equal(t, r.Name == "Name a", r.Me)
		assert.Equal(t, 1, r.Level)
	}
	require.NotNil(t, sv.Ledger)
	assert.Equal(t, int64(2), sv.Ledger.Msgs)
	assert.NotEmpty(t, sv.Ledger.Sources)
	assert.NotEmpty(t, sv.Cast)
	assert.Empty(t, sv.Past)

	for _, sec := range help.Help() {
		assert.NotEqual(t, "seasons", sec.ID, "the season's numbers have their own tab")
	}
}

// TestBestiaryCountsOnlyKills: a raid boss that got away isn't a kill.
func TestBestiaryCountsOnlyKills(t *testing.T) {
	for outcome, want := range map[game.RaidOutcome]int{game.Killed: 1, game.Wounded: 0, game.Escaped: 0} {
		s := openTestStore(t)
		require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 1)}, ingest.Cursor{}))
		killRaidNow(t, s, "a")
		_, err := s.db.Exec(`UPDATE kills SET outcome = ? WHERE kind = 'raid'`, outcome)
		require.NoError(t, err)
		cast, err := s.Cast("a", t0.Add(time.Hour))
		require.NoError(t, err)
		kills := 0
		for _, c := range cast {
			kills += c.Kills
		}
		assert.Equal(t, want, kills, outcome)
	}
}
