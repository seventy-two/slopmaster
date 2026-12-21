package store

import (
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestChatClock (R1): a raid boss ages only while people chat; a gap
// between their messages counts ten minutes at most, and bots and voice
// don't move it.
func TestChatClock(t *testing.T) {
	s := openTestStore(t)
	chatTime = true
	t.Cleanup(func() { chatTime = false })
	at := t0
	id := uint64(1)
	say := func(gap time.Duration, h ingest.Hit) {
		at = at.Add(gap)
		h.MsgID, h.At = id, at
		id++
		require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	}
	say(5*time.Minute, hit(0, "a", 1))
	age, err := raidAge(s.db, 0, at)
	require.NoError(t, err)
	assert.Equal(t, int64(300), age)
	// A night off counts ten minutes.
	say(8*time.Hour, hit(0, "a", 1))
	age, err = raidAge(s.db, 0, at)
	require.NoError(t, err)
	assert.Equal(t, int64(900), age)
	// Between messages it runs on for up to ten minutes, then stops.
	age, err = raidAge(s.db, 0, at.Add(3*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, int64(900+180), age)
	age, err = raidAge(s.db, 0, at.Add(5*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(1500), age)
	// A bot or a voice tick doesn't wind it.
	bot := hit(0, "bot", 1)
	bot.Bot = true
	say(2*time.Hour, bot)
	voice := hit(0, "v", 60)
	voice.Voice = true
	say(time.Hour, voice)
	age, err = raidAge(s.db, 0, at)
	require.NoError(t, err)
	assert.Equal(t, int64(1500), age)

	// Busy chat brings it to 3 h 30 m of chat time: halfway through tiring.
	for range 38 { // the first adds nothing (the clock had stopped at 1,500), then 5 minutes each
		say(5*time.Minute, hit(0, "b", 1))
	}
	_, _, boss, err := raidAt(s.db, at)
	require.NoError(t, err)
	assert.Equal(t, int64(game.RaidBaseHP/2), boss.HP, "half its HP gone to tiring")

	// The page projects the tiring times from the chat clock and says when
	// it stops.
	st, err := s.State("", at)
	require.NoError(t, err)
	assert.Equal(t, at.Unix()+game.ChatGapSecs, st.Threat.ClockStops)
	assert.Equal(t, at.Unix(), st.Threat.At)
	age, err = raidAge(s.db, 0, at)
	require.NoError(t, err)
	assert.Equal(t, at.Unix()+game.TireTo-age, st.Threat.TireTo)
}

// TestChatClockNextBoss (R1): the next raid boss's age starts from the
// chat clock at the kill, plus the minute it takes to arrive.
func TestChatClockNextBoss(t *testing.T) {
	s := openTestStore(t)
	chatTime = true
	t.Cleanup(func() { chatTime = false })
	raidArrival = func() int64 { return game.RaidArrivalSecs }
	t.Cleanup(func() { raidArrival = func() int64 { return 0 } })
	require.NoError(t, s.Apply([]ingest.Hit{chatAt(1, "a", 1, t0.Add(10*time.Hour))}, ingest.Cursor{}))
	clock, _, err := chatClock(s.db, t0.Add(10*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, t0.Unix()+game.ChatGapSecs, clock)
	killRaidNow(t, s, "b") // at t0, but the clock has moved on
	var clockStart int64
	require.NoError(t, s.db.QueryRow(`SELECT clock_start FROM raids WHERE idx = 1`).Scan(&clockStart))
	assert.Equal(t, t0.Unix()+game.ChatGapSecs+game.RaidArrivalSecs, clockStart)
}
