package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// noShadows turns BotShadow off for a test of the bots' own messages.
func noShadows(t *testing.T) {
	t.Helper()
	BotShadow = false
	t.Cleanup(func() { BotShadow = true })
}

// TestBotShadows: with four people chatting, a bot's own message counts,
// and it gets about a quarter of everyone's messages as its own too.
func TestBotShadows(t *testing.T) {
	s := openTestStore(t)
	bot := hit(1, "evelyn", 30)
	bot.Bot = true
	require.NoError(t, s.Apply([]Hit{bot}, Cursor{}))
	var dealt, msgs int64
	require.NoError(t, s.db.QueryRow(`SELECT dealt, messages FROM users WHERE id = 'evelyn'`).Scan(&dealt, &msgs))
	assert.Equal(t, int64(1), msgs, "a bot's own message counts")
	assert.Positive(t, dealt)

	var hits []Hit
	for i := range 2000 {
		hits = append(hits, hit(uint64(100+i), fmt.Sprintf("p%d", i%4), 30))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	require.NoError(t, s.db.QueryRow(`SELECT messages FROM users WHERE id = 'evelyn'`).Scan(&msgs))
	assert.InDelta(t, 501, msgs, 80, "its own and about one in four of 2,000 messages")
	var bot1 int
	require.NoError(t, s.db.QueryRow(`SELECT bot FROM users WHERE id = 'evelyn'`).Scan(&bot1))
	assert.Equal(t, 1, bot1)
}
