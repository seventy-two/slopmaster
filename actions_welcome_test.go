package main

import (
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWelcomePack: every player gets one, it opens without a key, and it
// holds the kits, chests and keys.
func TestWelcomePack(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Ann"))
	_, err := s.db.Exec(`INSERT INTO items (user, slot, rarity, name, affixes, kind, data, source, at)
	 SELECT id, '', 0, 'Welcome Pack', '[]', 'chest', '{"id":0,"kind":"chest","rarity":0,"thing":"welcome"}', 'a gift', 0 FROM users`)
	require.NoError(t, err)
	st, err := s.State("a", t0)
	require.NoError(t, err)
	var pack int64
	for _, it := range st.Me.Items {
		if it.Thing == "welcome" {
			pack = it.ID
			assert.Equal(t, "Open", it.Action)
			assert.Empty(t, it.Why)
		}
	}
	require.NotZero(t, pack)
	_, err = s.Use("a", pack, t0)
	require.NoError(t, err)
	st, err = s.State("a", t0)
	require.NoError(t, err)
	got := map[string]int{}
	for _, it := range st.Me.Items {
		got[it.Thing]++
	}
	assert.Zero(t, got["welcome"], "the pack is used up")
	assert.Equal(t, 5, got["repair"])
	assert.Equal(t, 5, got["medkit"])
	for _, id := range []string{"artchest", "redkey", "pupchest", "orangekey", "crate", "crowbar"} {
		assert.Equal(t, 1, got[id], id)
	}
	assert.Len(t, game.WelcomePack, 16)
}
