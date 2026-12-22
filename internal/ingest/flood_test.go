package ingest

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var noon = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// say is a message sent secs after noon.
func say(id int, user, content string, secs int) string {
	return line(id, user, content, func(r map[string]any) { r["timestamp"] = noon.Add(time.Duration(secs) * time.Second) })
}

func readAll(t *testing.T, lines ...string) []Hit {
	path := filepath.Join(t.TempDir(), "log")
	appendLog(t, path, lines...)
	hits, _, err := (&Ingester{Path: path, GuildID: guild, Bots: map[string]bool{"bot": true}}).Read(Cursor{}, false)
	require.NoError(t, err)
	return hits
}

func TestNumbersDoNothing(t *testing.T) {
	for _, s := range []string{"151", " 20 ", "1,234", "#12!", "3.", "<@123> 7", "1 2 3"} {
		assert.True(t, numbersOnly(s), s)
	}
	for _, s := range []string{"", "!!", "7 bosses", "7:30", "3k", "https://x.io/1", ":3", "lol"} {
		assert.False(t, numbersOnly(s), s)
	}
	assert.Len(t, readAll(t, say(1, "a", "151", 0), say(2, "a", "152", 1), say(3, "a", "152 what", 2)), 1)
	upload := line(4, "a", "152", func(r map[string]any) { r["attachments"] = 1 })
	assert.Len(t, readAll(t, upload), 1, "a picture with a number still counts")
}

func TestRepeatsDoNothing(t *testing.T) {
	hits := readAll(t,
		say(1, "a", "huh?", 0), say(2, "a", "Huh?", 5), say(3, "b", "huh?", 6),
		say(4, "a", "nnnnn", 10), say(5, "a", "nnnnnnnn", 11),
		say(6, "a", "huh?", 124), say(7, "a", "huh?", 125+120))
	var ids []uint64
	for _, h := range hits {
		ids = append(ids, h.MsgID)
	}
	// 6 is within two minutes of 2, itself a repeat; 7 is past it.
	assert.Equal(t, []uint64{1, 3, 4, 7}, ids)
}

func TestFloodsDoNothing(t *testing.T) {
	var fast, slow, bot []string
	for i := range 60 {
		fast = append(fast, say(i+1, "a", fmt.Sprintf("message %d", i), i))
		slow = append(slow, say(i+1, "a", fmt.Sprintf("message %d", i), i*5))
		bot = append(bot, line(i+1, "bot", "7", func(r map[string]any) { r["bot"] = true }))
	}
	assert.Len(t, readAll(t, fast...), FloodMinute)
	assert.Len(t, readAll(t, slow...), 60, "12 a minute is just talking")
	assert.Len(t, readAll(t, bot...), 60, "bots are left alone")
	assert.Len(t, readAll(t, append(fast, say(99, "a", "sorry", 125))...), FloodMinute+1, "counts again after slowing down")

	var steady []string
	for i := range 180 { // 18 a minute for ten minutes
		steady = append(steady, say(i+1, "a", fmt.Sprintf("message %d", i), i*10/3))
	}
	assert.Len(t, readAll(t, steady...), FloodTen)
}

// A restart reads back the end of the log, and reading the same lines twice
// (an error saving them) judges them the same way.
func TestFloodSurvivesRestartAndRereading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	for i := range 25 {
		appendLog(t, path, say(i+1, "a", fmt.Sprintf("message %d", i), i))
	}
	in := &Ingester{Path: path, GuildID: guild}
	hits, cur, err := in.Read(Cursor{}, false)
	require.NoError(t, err)
	require.Len(t, hits, FloodMinute)
	again, _, err := in.Read(Cursor{}, false)
	require.NoError(t, err)
	assert.Equal(t, hits, again)

	appendLog(t, path, say(50, "a", "still going", 30))
	hits, _, err = (&Ingester{Path: path, GuildID: guild}).Read(cur, false)
	require.NoError(t, err)
	assert.Empty(t, hits)
}
