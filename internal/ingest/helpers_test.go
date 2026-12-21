package ingest

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	guild   = "g1"
	channel = "c1"
)

func line(id int, author, content string, mod func(map[string]any)) string {
	r := map[string]any{
		"id": fmt.Sprint(id), "guild_id": guild, "channel_id": channel,
		"author_id": author, "author_name": "Name " + author, "type": 0,
		"timestamp": time.Date(2026, 12, 9, 12, 0, id%60, 0, time.UTC), "content": content,
	}
	if mod != nil {
		mod(r)
	}
	b, _ := json.Marshal(r)
	return string(b) + "\n"
}

func appendLog(t *testing.T, path string, lines ...string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	require.NoError(t, err)
	defer f.Close()
	for _, l := range lines {
		_, err := f.WriteString(l)
		require.NoError(t, err)
	}
}

func voiceLine(id int, user string, secs int) string {
	return line(id, user, "", func(r map[string]any) {
		r["type"] = messageTypeVoice
		r["channel_id"] = "voice1"
		r["voice_seconds"] = secs
	})
}

// prose is n characters of ordinary-looking text with no short piece repeated
// in a row, so the spam rule leaves its count alone.
func prose(n int) string {
	const s = "the quick brown fox jumps over the lazy dog and keeps running far "
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(s)
	}
	return b.String()[:n]
}
