package main

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

func TestRaidHitsBackEveryTenth(t *testing.T) {
	s := openTestStore(t)
	// Raid boss 1 has 5,000 HP: nothing at 499 damage, an attack at 500.
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 199), hit(2, "b", 100)}, Cursor{}))
	_, dmg, _, err := currentRaid(s.db)
	require.NoError(t, err)
	if dmg >= 500 { // crits
		t.Skip("crit rolled")
	}
	assert.Empty(t, eventsOf(t, s))
	assert.Equal(t, 100.0, vitalsAt(t, s, "b", t0).hp)

	require.NoError(t, s.Apply([]Hit{hit(3, "c", 1+int(499-dmg))}, Cursor{}))
	es := eventsOf(t, s)
	require.Len(t, es, 1)
	assert.Equal(t, "attack", es[0].Kind)
	assert.Contains(t, es[0].Text, "hits back at 90%: 25% of the HP of 3 players")
	assert.Equal(t, 75.0, vitalsAt(t, s, "b", t0).hp, "everyone who hurt it, the newest hitter too")
	assert.Equal(t, 75.0, vitalsAt(t, s, "c", t0).hp)
	assert.InDelta(t, 90, vitalsAt(t, s, "b", t0.Add(game.RegenSeconds*15/100*time.Second)).hp, 0.5, "and it regenerates")
}

func TestKnockedOutPlayersCantHitTheRaid(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50), hit(2, "b", 50)}, Cursor{}))
	require.NoError(t, setHP(s.db, "a", 10, t0))
	require.NoError(t, s.Apply([]Hit{hit(3, "b", 400)}, Cursor{}))

	a := vitalsAt(t, s, "a", t0)
	assert.True(t, a.out)
	assert.Equal(t, int64(game.KnockoutSeconds), a.backIn)
	es := eventsOf(t, s)
	require.Len(t, es, 2)
	assert.Equal(t, "knockout", es[1].Kind)
	assert.Regexp(t, `^☠️ .+ Name a\.$`, es[1].Text)
	news, err := s.News(0)
	require.NoError(t, err)
	require.Empty(t, news, "knockouts aren't news for now (18 Dec 2026)")

	_, before, _, _ := currentRaid(s.db)
	st0, _ := s.State("a", t0)
	require.NoError(t, s.Apply([]Hit{hit(4, "a", 30)}, Cursor{}))
	_, after, _, _ := currentRaid(s.db)
	st1, _ := s.State("a", t0)
	assert.Equal(t, before, after, "the raid boss is out of reach")
	assert.Greater(t, st1.Me.Boss.Dmg, st0.Me.Boss.Dmg, "their own boss isn't")
	assert.True(t, st1.Me.Out)

	// It wears off, at full HP.
	later := t0.Add(game.KnockoutSeconds * time.Second)
	back := vitalsAt(t, s, "a", later)
	assert.False(t, back.out)
	assert.Equal(t, float64(back.max), back.hp)
	var dealt0, dealt1 int64
	require.NoError(t, s.db.QueryRow(`SELECT raid_dealt FROM users WHERE id = 'a'`).Scan(&dealt0))
	h := hit(5, "a", 100)
	h.At = later
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	require.NoError(t, s.db.QueryRow(`SELECT raid_dealt FROM users WHERE id = 'a'`).Scan(&dealt1))
	assert.Greater(t, dealt1, dealt0, "they hit the raid again")
}

func TestRaidKillBringsEveryoneBack(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
	require.NoError(t, setHP(s.db, "a", 0, t0))
	require.NoError(t, s.Apply([]Hit{hit(2, "c", 50)}, Cursor{}))
	require.NoError(t, setHP(s.db, "c", 30, t0))
	_, _, boss, _ := currentRaid(s.db)
	// b kills it in one go: lots of attacks on the way, b's death included,
	// so b deals it all through a Vorpal-free cheat: damage straight in.
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, "b", "Name b"))
	require.NoError(t, dealRaid(tx, "b", boss.HP, rand.New(rand.NewPCG(1, 2)), t0))
	require.NoError(t, tx.Commit())
	a := vitalsAt(t, s, "a", t0)
	assert.False(t, a.out)
	assert.Equal(t, float64(a.max), a.hp)
	c := vitalsAt(t, s, "c", t0)
	assert.Equal(t, float64(c.max), c.hp, "the merely hurt are healed to full too")
}

func TestOnlyVariantsRage(t *testing.T) {
	for _, v := range []game.Variant{game.Normal, game.Void} {
		s := openTestStore(t)
		_, err := s.db.Exec(`UPDATE raids SET variant = ?`, v)
		require.NoError(t, err)
		for _, u := range []string{"a", "b", "c"} {
			require.NoError(t, s.TouchUser(u, "Name "+u))
			_, err := s.db.Exec(`INSERT INTO raid_dmg (raid, user, dmg) VALUES (0, ?, 100)`, u)
			require.NoError(t, err)
		}
		idx, _, boss, err := currentRaid(s.db)
		require.NoError(t, err)
		rng := rand.New(rand.NewPCG(7, 7))
		for i := 0; i < 1000; i++ {
			tx, err := s.db.Begin()
			require.NoError(t, err)
			require.NoError(t, bossAttack(tx, idx, boss, 5, rng, t0))
			_, err = tx.Exec(`UPDATE users SET hp = -1, out = 0`)
			require.NoError(t, err)
			require.NoError(t, tx.Commit())
		}
		var rages int
		require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = 'rage'`).Scan(&rages))
		if v == game.Normal {
			assert.Zero(t, rages)
			continue
		}
		assert.InDelta(t, 100, rages, 30, "about one threshold in ten")
		var text string
		require.NoError(t, s.db.QueryRow(`SELECT text FROM events WHERE kind = 'rage' LIMIT 1`).Scan(&text))
		assert.Regexp(t, `^💢 Void-.+ flies into a rage and goes for Name [abc]: \d+ damage\. Name [abc] is out of the raid\.$`, text)
	}
}

func TestMedkit(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", game.Item{Kind: game.KindKit, Thing: "medkit"})
	_, err := s.Use("a", id, t0)
	assert.ErrorContains(t, err, "already at full health")

	// Hurt but up: back to full, not half.
	require.NoError(t, setHP(s.db, "a", 10, t0))
	msg, err := s.Use("a", id, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "full health (100 HP)")
	assert.Equal(t, 100.0, vitalsAt(t, s, "a", t0).hp)
	id = give(t, s, "a", game.Item{Kind: game.KindKit, Thing: "medkit"})

	require.NoError(t, setHP(s.db, "a", 0, t0))
	st, _ := s.State("a", t0)
	for _, it := range st.Me.Items {
		assert.Empty(t, it.Why, "a knocked-out player can use it")
	}
	msg, err = s.Use("a", id, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "Back on your feet at full health (100 HP)")
	a := vitalsAt(t, s, "a", t0)
	assert.False(t, a.out)
	assert.Equal(t, 100.0, a.hp)
}

func TestShop(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	_, err := s.db.Exec(`UPDATE users SET slopcoin = 320`)
	require.NoError(t, err)

	msg, err := s.Buy("a", "medkit", t0)
	require.NoError(t, err)
	assert.Equal(t, "Bought a Medkit for 250 slopcoin (70 left).", msg)
	_, err = s.Buy("a", "gold", t0)
	assert.ErrorContains(t, err, "costs 300 slopcoin; you have 70")
	_, err = s.Buy("a", "vorpal", t0)
	assert.ErrorContains(t, err, "doesn't sell that")

	st, err := s.State("a", t0)
	require.NoError(t, err)
	assert.Equal(t, int64(70), st.Me.Slopcoin)
	require.Len(t, st.Me.Items, 1)
	assert.Equal(t, "the shop", st.Me.Items[0].Source)
	assert.Len(t, st.Shop, len(game.Shop)+1, "and the daily deal")
	assert.True(t, st.Shop[len(st.Shop)-1].Deal)
}

func TestVampiricWeaponsHeal(t *testing.T) {
	s := openTestStore(t)
	it := weapon(3, false)
	it.Weapon.Attr = game.AttrVampire
	id := give(t, s, "a", it)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	require.NoError(t, setHP(s.db, "a", 50, t0))
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 100)}, Cursor{}))
	var rd int64
	require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits WHERE user = 'a'`).Scan(&rd))
	// 36% of max HP for each tenth (500) of the raid boss taken off.
	assert.InDelta(t, 50+36*float64(rd)/500, vitalsAt(t, s, "a", t0).hp, 0.01)
}

func TestNewsForEvelyn(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	require.NoError(t, addEvent(s.db, "attack", "quiet", false, t0))
	require.NoError(t, addEvent(s.db, "knockout", "☠️ loud", true, t0))
	in := &Internal{Store: s, Mu: &sync.Mutex{}, Now: func() time.Time { return t0 }}
	rec := httptest.NewRecorder()
	in.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/news?after=0", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("X-Slop-DB"))
	var es []EventView
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &es))
	require.Len(t, es, 1)
	assert.Equal(t, "☠️ loud", es[0].Text)
}

// TestKnockoutEndsArtefacts: a knocked-out player loses every artefact running.
func TestKnockoutEndsArtefacts(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
	require.NoError(t, startEffect(s.db, "a", game.EffectLuck, t0))
	_, err := s.db.Exec(`UPDATE users SET boost = 4, boost_until = ? WHERE id = 'a'`, t0.Add(time.Hour).Unix())
	require.NoError(t, err)
	require.NoError(t, setHP(s.db, "a", 0, t0))
	me := mine(t, s, "a")
	assert.Equal(t, 1, me.Boost)
	assert.Empty(t, me.Effects)
}

// TestEarlyRaidsHitSofter: the first raid boss's sweeps are 30% of full
// size, growing 7% a raid kill (17 Dec 2026, the user).
func TestEarlyRaidsHitSofter(t *testing.T) {
	s := openTestStore(t)
	sweepKills = func(idx int) int { return idx }
	defer func() { sweepKills = func(int) int { return 10 } }()
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 199), hit(2, "b", 100)}, Cursor{}))
	_, dmg, _, err := currentRaid(s.db)
	require.NoError(t, err)
	if dmg >= 500 {
		t.Skip("crit rolled")
	}
	require.NoError(t, s.Apply([]Hit{hit(3, "c", 1+int(499-dmg))}, Cursor{}))
	es := eventsOf(t, s)
	require.Len(t, es, 1)
	assert.Contains(t, es[0].Text, "hits back at 90%: 8% of the HP of 3 players")
	assert.InDelta(t, 100-25*0.3, vitalsAt(t, s, "b", t0).hp, 0.01)
}

// TestRaidPostsEveryFifth: only every fifth raid boss's kill is posted to
// Discord (18 Dec 2026, the user).
func TestRaidPostsEveryFifth(t *testing.T) {
	s := openTestStore(t)
	game.RaidPostEvery = 5
	defer func() { game.RaidPostEvery = 1 }()
	posted := 0
	for i := range 5 {
		_, _, b, err := currentRaid(s.db)
		require.NoError(t, err)
		require.NoError(t, s.Apply([]Hit{hit(uint64(100+i), "a", 1)}, Cursor{}))
		tx, err := s.db.Begin()
		require.NoError(t, err)
		require.NoError(t, dealRaid(tx, "a", b.HP, rand.New(rand.NewPCG(1, uint64(i))), t0))
		require.NoError(t, tx.Commit())
		ann, err := s.Announcements(0)
		require.NoError(t, err)
		posted = 0
		for _, k := range ann {
			if k.Kind == "raid" {
				posted++
			}
		}
		if i < 4 {
			assert.Zero(t, posted, "raid boss %d isn't posted", i+1)
		}
	}
	assert.Equal(t, 1, posted, "the fifth is")
}
