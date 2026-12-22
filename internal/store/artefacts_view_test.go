package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
)

// The Players list carries everyone's running artefacts, damage first, each
// until it ends.
func TestPlayersShowRunningArtefacts(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 10), hit(2, "b", 10)}, ingest.Cursor{}))
	for _, e := range []game.Effect{game.EffectVenom, game.EffectShield} {
		require.NoError(t, startEffect(s.db, "a", e, t0))
	}
	_, err := s.db.Exec(`UPDATE users SET boost = 4, boost_until = ? WHERE id = 'a'`, t0.Unix()+60)
	require.NoError(t, err)

	of := func(at time.Time) map[string][]string {
		st, err := s.State("b", at)
		require.NoError(t, err)
		out := map[string][]string{}
		for _, p := range st.Players {
			for _, a := range p.Artefacts {
				assert.Greater(t, a.Until, at.Unix())
				out[p.ID] = append(out[p.ID], a.Thing)
			}
		}
		return out
	}
	assert.Equal(t, map[string][]string{"a": {"qd", "shield", "venom"}}, of(t0))
	assert.Equal(t, map[string][]string{"a": {"shield", "venom"}}, of(t0.Add(2*time.Minute)), "Quad Damage has ended")
	assert.Empty(t, of(t0.Add(3*time.Hour)))
}
