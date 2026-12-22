package store

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRallyIsBookedToTheRalliers (M1): Rally's extra tenth goes under the
// names of those rallying, in equal parts; the hitter keeps their own.
func TestRallyIsBookedToTheRalliers(t *testing.T) {
	noShadows(t)
	s := openTestStore(t)
	bot := hit(3, "bot", 10)
	bot.Bot = true
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "b", 10), hit(2, "c", 10), bot, hit(50, "a", 100)}, ingest.Cursor{}))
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

// TestLedger (M7): damage by source, messages, artefacts, slopcoin and
// buys add up for each player and day, and Help shows the server's.
func TestLedger(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "poison5"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "b", 50), hit(2, "a", 100)}, ingest.Cursor{}))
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

// TestThunderclapHasItsOwnLine: its slices are booked apart from Vorpal's,
// in the ledger and on the raid boss's breakdown.
func TestThunderclapHasItsOwnLine(t *testing.T) {
	s := openTestStore(t)
	gun := weapon(0, true)
	gun.Weapon.Uniques = []string{"thunder"}
	require.True(t, game.LoadoutOf(gun.Weapon).Thunder)
	wearNew(t, s, "a", gun)
	for i := range 60 {
		require.NoError(t, s.Apply([]ingest.Hit{chatAt(uint64(i+1), "a", 20, t0.Add(time.Duration(i)*time.Second))}, ingest.Cursor{}))
		if l := ledgerOf(t, s, "a"); l["raid:thunder"] > 0 {
			assert.Zero(t, l["raid:vorpal"])
			top, err := s.raidTop(0)
			require.NoError(t, err)
			names := map[string]int64{}
			for _, x := range top[0].Sources {
				names[x.Name] = x.N
			}
			assert.Positive(t, names["Thunderclap"])
			assert.NotContains(t, names, "Vorpal")
			return
		}
	}
	t.Fatal("no Thunderclap in 60 messages")
}
