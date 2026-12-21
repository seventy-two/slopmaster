package store

import (
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

func TestReviveAFriend(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50), hit(2, "b", 50)}, ingest.Cursor{}))
	require.NoError(t, setHP(s.db, "a", 0, t0))
	_, err := s.Revive("b", "a", t0)
	assert.ErrorContains(t, err, "no Medkit")
	give(t, s, "b", thing("medkit"))
	assert.Equal(t, 1, mine(t, s, "b").Medkits)
	msg, err := s.Revive("b", "a", t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "Name a")
	assert.False(t, vitalsAt(t, s, "a", t0).out)
	assert.Zero(t, mine(t, s, "b").Medkits)
	_, err = s.Revive("b", "a", t0)
	assert.Error(t, err)
	news, err := s.News(0)
	require.NoError(t, err)
	assert.Equal(t, "🩹 Name b gets Name a back on their feet.", news[len(news)-1].Text)
}
