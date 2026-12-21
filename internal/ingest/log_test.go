package ingest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIngestFilters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &Ingester{Path: path, GuildID: guild, ChannelID: channel}
	appendLog(t, path, line(1, "a", "before the game", nil))

	hits, cur, err := in.Read(Cursor{}, true)
	require.NoError(t, err)
	assert.Empty(t, hits, "first run starts at the end")

	appendLog(t, path,
		line(2, "a", "hello there", nil),
		line(3, "b", "a bot", func(r map[string]any) { r["bot"] = true }),
		line(4, "a", "other channel", func(r map[string]any) { r["channel_id"] = "c2" }),
		line(5, "a", "other guild", func(r map[string]any) { r["guild_id"] = "g2" }),
		line(6, "a", "!weather bristol", nil),
		line(7, "a", "joined", func(r map[string]any) { r["type"] = 7 }),
		line(8, "b", "a reply", func(r map[string]any) { r["type"] = 19; r["reply_to"] = "2" }),
		line(9, "a", "<:only:123> <@456>", nil),
		"not json\n",
		`{"id":"10","guild_id":"g1","channel_id":"c1","author_id":"a","type":0,"content":"half a li`,
	)
	hits, cur, err = in.Read(cur, false)
	require.NoError(t, err)
	require.Len(t, hits, 2)
	assert.Equal(t, uint64(2), hits[0].MsgID)
	assert.Equal(t, 11, hits[0].Chars)
	assert.False(t, hits[0].Reply)
	assert.Equal(t, "Name a", hits[0].Name)
	assert.True(t, hits[1].Reply)
	assert.Equal(t, uint64(8), cur.LastID)

	// With no channel set, every channel in the guild counts.
	everywhere := &Ingester{Path: path, GuildID: guild}
	hits, _, err = everywhere.Read(Cursor{Offset: 0}, false)
	require.NoError(t, err)
	var ids []uint64
	for _, h := range hits {
		ids = append(ids, h.MsgID)
	}
	assert.Equal(t, []uint64{1, 2, 4, 8}, ids)

	// The half-written line is finished later.
	appendLog(t, path, `ne"}`+"\n")
	hits, cur, err = in.Read(cur, false)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, uint64(10), hits[0].MsgID)

	// A replaced log is read from the start without repeats.
	require.NoError(t, os.WriteFile(path, []byte(line(2, "a", "hello there", nil)+line(11, "a", "new", nil)), 0600))
	hits, _, err = in.Read(cur, false)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, uint64(11), hits[0].MsgID)
}

func TestLongMessagesDoNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &Ingester{Path: path, GuildID: guild, ChannelID: channel}
	_, cur, err := in.Read(Cursor{}, true)
	require.NoError(t, err)
	appendLog(t, path,
		line(2, "a", "four\nshort\nlines\nhere", nil),
		line(3, "a", "Great question! Here's a breakdown:\n\n1. First\n2. Second\n3. Third", nil),
	)
	hits, cur, err := in.Read(cur, false)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, uint64(2), hits[0].MsgID)

	// One huge line is a paste too; a long link is just 15.
	appendLog(t, path,
		line(4, "a", prose(MaxMessageChars), nil),
		line(5, "a", prose(MaxMessageChars+1), nil),
		line(6, "a", "short https://example.com/"+strings.Repeat("y", 400), nil),
		line(7, "a", "", func(r map[string]any) { r["attachments"] = 1 }),
	)
	hits, _, err = in.Read(cur, false)
	require.NoError(t, err)
	var ids []uint64
	for _, h := range hits {
		ids = append(ids, h.MsgID)
	}
	assert.Equal(t, []uint64{4, 6, 7}, ids, "an image on its own counts now")
}

func TestIngestMissingLog(t *testing.T) {
	in := &Ingester{Path: filepath.Join(t.TempDir(), "none.jsonl")}
	hits, cur, err := in.Read(Cursor{Offset: 5}, false)
	require.NoError(t, err)
	assert.Empty(t, hits)
	assert.Equal(t, int64(5), cur.Offset)
}

func TestIngestVoiceTicks(t *testing.T) {
	assert.Equal(t, 8, VoiceChars(60), "500 an hour")
	assert.Equal(t, VoiceChars(VoiceMaxSeconds), VoiceChars(3600))

	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &Ingester{Path: path, GuildID: guild, ChannelID: channel}
	appendLog(t, path,
		line(100, "a", "hello", nil),
		voiceLine(150, "b", 60), // written before message 120 arrived
		line(120, "a", "late but earlier", nil),
		voiceLine(151, "a", 0),  // nothing to count
		voiceLine(152, "c", 60), // a voice channel, though the game's chat is c1
	)
	hits, cur, err := in.Read(Cursor{}, false)
	require.NoError(t, err)
	var got []string
	for _, h := range hits {
		got = append(got, fmt.Sprintf("%d %s %d %v", h.MsgID, h.UserID, h.Chars, h.Voice))
	}
	assert.Equal(t, []string{"100 a 5 false", "150 b 8 true", "120 a 16 false", "152 c 8 true"}, got)
	assert.Equal(t, uint64(120), cur.LastID)
	assert.Equal(t, uint64(152), cur.LastVoice)

	// A replaced log doesn't count ticks twice either.
	require.NoError(t, os.WriteFile(path, []byte(voiceLine(152, "c", 60)+voiceLine(153, "c", 60)), 0600))
	hits, _, err = in.Read(Cursor{Offset: 1 << 30, LastID: cur.LastID, LastVoice: cur.LastVoice}, false)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, uint64(153), hits[0].MsgID)
}
