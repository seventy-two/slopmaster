package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wop is an identified Weapon of Power, ready to list.
func wop() game.Item {
	it := weapon(3, true, "damage")
	it.Weapon.Identified = true
	return it
}

func coins(t *testing.T, s *Store, user string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, s.db.QueryRow(`SELECT slopcoin FROM users WHERE id = ?`, user).Scan(&n))
	return n
}

func setCoins(t *testing.T, s *Store, user string, n int64) {
	t.Helper()
	require.NoError(t, s.TouchUser(user, "Name "+user))
	_, err := s.db.Exec(`UPDATE users SET slopcoin = ? WHERE id = ?`, n, user)
	require.NoError(t, err)
}

func bagHas(t *testing.T, s *Store, user, name string) bool {
	t.Helper()
	for _, it := range mine(t, s, user).Items {
		if it.Name == name {
			return true
		}
	}
	return false
}

func listingOf(t *testing.T, s *Store, viewer string, at time.Time) []ListingView {
	t.Helper()
	ls, err := s.exchange(viewer, at)
	require.NoError(t, err)
	return ls
}

func vitalsAt(t *testing.T, s *Store, user string, at time.Time) vitals {
	t.Helper()
	v, err := loadVitals(s.db, user, at)
	require.NoError(t, err)
	return v
}

func eventsOf(t *testing.T, s *Store) []EventView {
	t.Helper()
	es, err := s.events(`ORDER BY id`)
	require.NoError(t, err)
	return es
}

// Review 3 (16 Dec 2026): the user's picks.

func wearNew(t *testing.T, s *Store, user string, it game.Item) int64 {
	t.Helper()
	id := give(t, s, user, it)
	_, err := s.Use(user, id, t0)
	require.NoError(t, err)
	return id
}

func withUniques(it game.Item, u ...string) game.Item {
	it.Weapon.Uniques = u
	return it
}

// killRaidNow has b deal the raid boss's HP in one go.
func killRaidNow(t *testing.T, s *Store, user string) {
	t.Helper()
	_, dmg, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, user, "Name "+user))
	require.NoError(t, dealRaid(tx, user, boss.HP-dmg, rand.New(rand.NewPCG(1, 2)), t0))
	require.NoError(t, tx.Commit())
}

// ladderBoss is a player's ladder boss now.
func ladderBoss(t *testing.T, s *Store, user string) game.Boss {
	t.Helper()
	p, err := loadPlayer(s.db, user)
	require.NoError(t, err)
	return p.boss()
}

// oldRaid makes the raid boss up an hour old, so killing it is a real
// fight rather than a quick kill (T8).
func oldRaid(t *testing.T, s *Store) {
	t.Helper()
	_, err := s.db.Exec(`UPDATE raids SET started = ? WHERE ended IS NULL`, t0.Add(-time.Hour).Unix())
	require.NoError(t, err)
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

// ledgerN is a player's ledger total for a key (all days).
func ledgerN(t *testing.T, s *Store, user, key string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, s.db.QueryRow(`SELECT COALESCE(SUM(n), 0) FROM ledger WHERE user = ? AND key = ?`, user, key).Scan(&n))
	return n
}

func ladderDealt(t *testing.T, s *Store, user string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, s.db.QueryRow(`SELECT dealt FROM users WHERE id = ?`, user).Scan(&n))
	return n
}

// chatAt is a person's message at a moment.
func chatAt(id uint64, user string, chars int, at time.Time) ingest.Hit {
	h := hit(id, user, chars)
	h.At = at
	return h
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

// s3Roster loads a one-boss Season 3 style roster for a test, as the
// main package's loadRoster reads SLOPMASTER_ROSTER.
func s3Roster(t *testing.T, boss string) {
	t.Helper()
	t.Cleanup(func() { game.SetRoster(game.DefaultRoster) })
	var r game.Roster
	require.NoError(t, json.Unmarshal([]byte(`{"pool":[`+boss+`]}`), &r))
	require.NoError(t, game.SetRoster(r))
}

// noShadows turns BotShadow off for a test of the bots' own messages.
func noShadows(t *testing.T) {
	t.Helper()
	BotShadow = false
	t.Cleanup(func() { BotShadow = true })
}

const (
	guild   = "g1"
	channel = "c1"
)

func line(id int, author, content string, mod func(map[string]any)) string {
	r := map[string]any{
		"id": fmt.Sprint(id), "guild_id": guild, "channel_id": channel,
		"author_id": author, "author_name": "Name " + author, "type": 0,
		"timestamp": time.Date(2026, 12, 9, 12, 0, id%60, 0, time.UTC), "content": content,
	}
	if mod != nil {
		mod(r)
	}
	b, _ := json.Marshal(r)
	return string(b) + "\n"
}

func appendLog(t *testing.T, path string, lines ...string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	require.NoError(t, err)
	defer f.Close()
	for _, l := range lines {
		_, err := f.WriteString(l)
		require.NoError(t, err)
	}
}

// openTestStore opens a fresh store for a test (see OpenTest: neutral
// bosses, no mutators or jobs, old-hand players, the first raid boss
// spawned at t0).
func openTestStore(t *testing.T) *Store {
	s, err := OpenTest(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

// newcomers makes players arrive as they really do: not joined, no Welcome
// Pack yet.
func newcomers(t *testing.T, s *Store) {
	require.NoError(t, s.NewcomersForTest())
}

// t0 is when test hits land.
var t0 = TestEpoch

func hit(id uint64, user string, chars int) ingest.Hit {
	return ingest.Hit{MsgID: id, UserID: user, Name: "Name " + user, Chars: chars, At: t0}
}

// give adds an item to a player's bag and returns its ID.
func give(t *testing.T, s *Store, user string, it game.Item) int64 {
	t.Helper()
	require.NoError(t, s.TouchUser(user, "Name "+user))
	id, err := addItem(s.db, user, it, "test", t0)
	require.NoError(t, err)
	return id
}

func weapon(level int, power bool, powerUps ...string) game.Item {
	w := &game.Weapon{Gun: "Minigun", Level: level, Power: power, PowerUps: powerUps}
	if power {
		w.Slots = 5 + level
	}
	return game.Item{Kind: game.KindWeapon, Rarity: game.Heroic, Weapon: w}
}

func thing(id string) game.Item { return game.Item{Kind: game.Things[id].Kind, Thing: id} }

func mine(t *testing.T, s *Store, user string) *MeView {
	t.Helper()
	st, err := s.State(user, t0)
	require.NoError(t, err)
	require.NotNil(t, st.Me)
	return st.Me
}

func mineAt(t *testing.T, s *Store, user string, at time.Time) *MeView {
	t.Helper()
	st, err := s.State(user, at)
	require.NoError(t, err)
	require.NotNil(t, st.Me)
	return st.Me
}

func find(me *MeView, id int64) ItemView {
	for _, it := range me.Items {
		if it.ID == id {
			return it
		}
	}
	return ItemView{}
}

func refused(t *testing.T, err error, want string) {
	t.Helper()
	why, ok := IsRefused(err)
	require.True(t, ok, "want a refusal, got %v", err)
	assert.Contains(t, why, want)
}

func mustCursor(t *testing.T, s *Store) ingest.Cursor {
	c, ok, err := s.Cursor()
	require.NoError(t, err)
	require.True(t, ok)
	return c
}

func ladderOf(t *testing.T, s *Store, user string) int {
	t.Helper()
	var n int
	require.NoError(t, s.db.QueryRow(`SELECT ladder FROM users WHERE id = ?`, user).Scan(&n))
	return n + 1
}

// prose is n characters of ordinary-looking text with no short piece repeated
// in a row, so the spam rule leaves its count alone.
func prose(n int) string {
	const s = "the quick brown fox jumps over the lazy dog and keeps running far "
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(s)
	}
	return b.String()[:n]
}
