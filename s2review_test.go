package main

import (
	"compress/gzip"
	"encoding/json"
	"net/http/httptest"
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
