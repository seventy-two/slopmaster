package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestArtefactsHoldAdrenaline: a running artefact holds its cost of the bar,
// a knockout lets go of it, and an Hourglass carries the hold on with the
// artefacts it lengthens (18 Dec 2026, the user).
func TestArtefactsHoldAdrenaline(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
	_, err := s.Use("a", give(t, s, "a", thing("shield")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("venom")), t0)
	require.NoError(t, err)
	assert.InDelta(t, 0, mine(t, s, "a").Adrenaline, 1e-9, "40 + 60 of 100")
	_, err = s.Use("a", give(t, s, "a", thing("booster")), t0)
	refused(t, err, "Booster needs 30 adrenaline; 0 is free")

	// An Hourglass needs 80: not until the others end.
	hg := give(t, s, "a", thing("hourglass"))
	_, err = s.Use("a", hg, t0.Add(59*time.Minute))
	refused(t, err, "Hourglass needs 80")
	assert.InDelta(t, 100, mineAt(t, s, "a", t0.Add(61*time.Minute)).Adrenaline, 1e-9, "all back after an hour")

	// Knocked out: the hold goes with the artefacts.
	_, err = s.Use("a", give(t, s, "a", thing("venom")), t0.Add(2*time.Hour))
	require.NoError(t, err)
	require.NoError(t, setHP(s.db, "a", 0, t0.Add(2*time.Hour)))
	assert.InDelta(t, 100, mineAt(t, s, "a", t0.Add(2*time.Hour)).Adrenaline, 1e-9)
}

// TestHourglassHolds: an Hourglass lengthens the holds too, and holds its own
// cost until the last thing it lengthened ends.
func TestHourglassHolds(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy")) // a bar of 200
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
	_, err := s.Use("a", give(t, s, "a", thing("charm")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("hourglass")), t0.Add(time.Minute))
	require.NoError(t, err)
	assert.InDelta(t, 80, mineAt(t, s, "a", t0.Add(time.Minute)).Adrenaline, 1e-9, "40 + 80 held")
	assert.InDelta(t, 80, mineAt(t, s, "a", t0.Add(80*time.Minute)).Adrenaline, 1e-9, "the charm runs 90 minutes now, and both hold on")
	assert.InDelta(t, 200, mineAt(t, s, "a", t0.Add(91*time.Minute)).Adrenaline, 1e-9)
}
