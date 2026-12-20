package main

import (
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDeactivate (20 Dec 2026): stopping a running artefact frees what it
// held at once, so the swap to a plainer gun goes through; nothing comes back.
func TestDeactivate(t *testing.T) {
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
	refused(t, err, "Stop one first")

	_, err = s.Deactivate("a", game.EffectShield, t0)
	refused(t, err, "isn't running")
	msg, err := s.Deactivate("a", game.EffectDamage, t0)
	require.NoError(t, err)
	assert.Equal(t, "Stopped 3× damage. Its adrenaline is free again.", msg)
	_, err = s.Deactivate("a", game.EffectDamage, t0)
	refused(t, err, "no damage artefact running")
	_, err = s.Use("a", id, t0)
	require.NoError(t, err, "the Charm's 40 fits a bar of 100")
	me := mine(t, s, "a")
	assert.Equal(t, 1, me.Boost)
	assert.Len(t, me.Effects, 1)
}
