package ingest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSoftened (S13): characters past 120 count a quarter.
func TestSoftened(t *testing.T) {
	assert.Equal(t, 50, Softened(50))
	assert.Equal(t, 120, Softened(120))
	assert.Equal(t, 145, Softened(220))
	assert.Equal(t, 165, Softened(MaxMessageChars))
	h, ok := (&Ingester{GuildID: guild}).parse([]byte(line(1, "a", prose(220), nil)))
	require.True(t, ok)
	assert.Equal(t, 145, h.Chars)
}

func TestCountChars(t *testing.T) {
	assert.Equal(t, 5, CountChars("hello"))
	assert.Equal(t, 11, CountChars("hello   \n\n world"))
	assert.Equal(t, 4, CountChars("look https://example.com/a/very/long/link"))
	assert.Equal(t, 2, CountChars("<:kek:123456789> hi <@123> <@!45> <#678> <@&9> <t:1700000000:R>"))
	assert.Equal(t, 3, CountChars("héé"))
	assert.Equal(t, 3, CountChars(strings.Repeat("x", 5000)), "spam")
	assert.Equal(t, 3, CountChars(strings.Repeat("a", 216)))
	assert.Equal(t, 18, CountChars(strings.Repeat("noodle", 60)))
	assert.Equal(t, 19, CountChars("fuck you hitler "+strings.Repeat("!", 140)))
	assert.Equal(t, 11, CountChars("e"+strings.Repeat("z", 60)+" health"))
	assert.Equal(t, 6, CountChars("hahahahahahahaha"))
	assert.Equal(t, 7, CountChars("a a a a a a a a a"))
	assert.Equal(t, 32, CountChars("that boss was too strong, really"), "ordinary chat is untouched")
	assert.Equal(t, 12, CountChars("bookkeeper!!"), "short doubles are fine")
	assert.Equal(t, 0, CountChars("   "))
}

func TestMessageChars(t *testing.T) {
	assert.Equal(t, 5, MessageChars("hello", 0, 0))
	assert.Equal(t, 4+15, MessageChars("look https://example.com/a/very/long/link", 0, 0), "a link is 15")
	assert.Equal(t, 30, MessageChars("https://a.example https://b.example", 0, 0))
	assert.Equal(t, 15, MessageChars("", 1, 0), "an image on its own")
	assert.Equal(t, 2+30+15, MessageChars("hi", 2, 1), "two uploads and a sticker")
	assert.Equal(t, 2, MessageChars("<:kek:123> hi", 0, 0), "custom emoji still count for nothing")
}

func TestLines(t *testing.T) {
	assert.Equal(t, 0, Lines("  \n "))
	assert.Equal(t, 1, Lines("one line"))
	assert.Equal(t, 1, Lines("\n\none line\n\n"))
	assert.Equal(t, 4, Lines("a\nb\nc\nd"))
	assert.Equal(t, 5, Lines("para one\n\npara two\n\npara three"), "blank lines between paragraphs count")
	assert.Equal(t, 3, Lines("a\r\nb\r\nc"))
}

// TestCodeBlocks: a table in ``` (Evelyn's stock prices) counts by its
// visible text, and its rows aren't a wall of text; the length limit stays.
func TestCodeBlocks(t *testing.T) {
	ticker := "```ansi\nTSLA   365.14  \x1b[2;32m+15.97\x1b[0m\nDIS    132.82  \x1b[2;32m+1.12\x1b[0m\nSPCX   147.46  \x1b[2;32m+2.70\x1b[0m\nANT    123.21  \x1b[2;32m+1.57\x1b[0m\nGME    26.56   \x1b[2;31m-0.20\x1b[0m\n```"
	assert.LessOrEqual(t, Lines(ticker), MaxLines, "rows in a code block aren't lines")
	h, ok := (&Ingester{GuildID: guild}).parse([]byte(line(1, "a", ticker, nil)))
	require.True(t, ok, "the ticker counts")
	assert.Equal(t, CountChars(ticker), h.Chars)
	assert.Equal(t, CountChars("TSLA 365.14 +15.97 DIS 132.82 +1.12 SPCX 147.46 +2.70 ANT 123.21 +1.57 GME 26.56 -0.20"), CountChars(ticker))
	assert.Equal(t, 5, Lines("a\nb\nc\nd\ne"), "plain lines still count")
	assert.Equal(t, 3, Lines("look:\n```\nx\ny\nz\n```\nthat's it"))
}
