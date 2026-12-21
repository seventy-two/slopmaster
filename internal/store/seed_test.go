package store

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &ingest.Ingester{Path: path, GuildID: guild, ChannelID: channel}
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	rec := func(id int, author string, at time.Time, chars int) string {
		return line(id, author, prose(chars), func(r map[string]any) { r["timestamp"] = at })
	}
	var lines []string
	lines = append(lines, rec(1, "old", now.Add(-10*24*time.Hour), 300)) // too old
	for i := 0; i < 60; i++ {
		lines = append(lines, rec(100+i, fmt.Sprint("p", i%3), now.Add(-time.Duration(i)*time.Hour), 300))
	}
	appendLog(t, path, lines...)

	s := openTestStore(t)
	n, err := Seed(s, in, now, 7*24*time.Hour, false)
	require.NoError(t, err)
	assert.Equal(t, 60, n)

	st, err := s.State("", now)
	require.NoError(t, err)
	require.Len(t, st.Players, 3, "the too-old message's author never played")
	for _, p := range st.Players {
		assert.Equal(t, int64(20*ingest.Softened(300)), p.Dealt, "their characters count as damage (long ones softened)")
		assert.Nil(t, p.Weapon, "no kills, no loot")
		assert.Equal(t, "Boss 1", p.Boss)
	}
	assert.Equal(t, 0, st.Raid.Idx, "the first raid boss")
	assert.Zero(t, st.Raid.Dmg, "untouched")
	assert.Empty(t, st.Kills)
	assert.Empty(t, st.Hits)

	// The cursor is at the end: the same messages never count twice.
	hits, _, err := in.Read(mustCursor(t, s), false)
	require.NoError(t, err)
	assert.Empty(t, hits)

	_, err = Seed(s, in, now, 7*24*time.Hour, false)
	assert.ErrorIs(t, err, errAlreadyStarted)
}
