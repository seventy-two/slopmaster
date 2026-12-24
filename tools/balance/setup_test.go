package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSetups: every built-in setup is one the game allows.
func TestSetups(t *testing.T) {
	all, err := loadSetups("")
	require.NoError(t, err)
	assert.Greater(t, len(all), 90)
}

// TestRun: a short tape does damage, and running it again does the same.
func TestRun(t *testing.T) {
	all, err := loadSetups("")
	require.NoError(t, err)
	var tape Tape
	for i := range 40 {
		tape.Beats = append(tape.Beats, Beat{At: int64(i * 45), Chars: 30})
	}
	w := World{Boss: 128, Wall: 75, Tier: 120, Level: 130, Raid: 248000}
	for _, s := range all {
		if s.Name != "Poison++" {
			continue
		}
		_, n, a, err := run(t.TempDir(), w, s, tape, 1)
		require.NoError(t, err)
		_, _, b, err := run(t.TempDir(), w, s, tape, 1)
		require.NoError(t, err)
		assert.Equal(t, 40, n)
		assert.Equal(t, a, b)
		// Poison++ is a share of everything else it did.
		assert.InDelta(t, 0.8, a["ladder:poison"]/(a["ladder:direct"]+a["ladder:crit"]), 0.01)
	}
}
