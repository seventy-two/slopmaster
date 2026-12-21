package store

import (
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDailyJobs (M6): three jobs a day from the date, two your own and one
// for everyone; finishing one pays once, and the group job pays everyone
// who helped, bots excepted.
func TestDailyJobs(t *testing.T) {
	jobs := game.DailyJobs(dealDay(t0)) // 9 Dec 2026
	require.Len(t, jobs, 3)
	assert.Equal(t, game.DailyJobs(dealDay(t0)), jobs, "the same all day")
	assert.False(t, jobs[0].Group || jobs[1].Group)
	assert.True(t, jobs[2].Group)
	require.Equal(t, game.JobRaidMsgs, jobs[0].Kind)
	assert.Equal(t, "Hit the raid boss with 15 messages", jobs[0].Text)
	assert.Equal(t, []string{"crate7"}, jobs[0].Reward.Things)
	assert.Equal(t, "a Legendary Crate, an Artefact Chest and a Red Key", jobs[2].Reward.Text)

	s := openTestStore(t)
	dailyJobs = game.DailyJobs
	var hs []ingest.Hit
	for i := range 16 {
		hs = append(hs, hit(uint64(10+i), "a", 20))
	}
	require.NoError(t, s.Apply(hs, ingest.Cursor{}))
	assert.True(t, bagHas(t, s, "a", "Ancient Crate"), "paid at 15")
	assert.Zero(t, coins(t, s, "a"))
	me := mine(t, s, "a")
	require.Len(t, me.Jobs, 3)
	assert.Equal(t, 16, me.Jobs[0].Have)
	assert.True(t, me.Jobs[0].Paid)

	// The group job (30 crits on the raid boss today).
	require.Equal(t, game.JobRaidCrits, jobs[2].Kind)
	bot := hit(99, "bot", 10)
	bot.Bot = true
	require.NoError(t, s.Apply([]ingest.Hit{hit(100, "b", 10), bot}, ingest.Cursor{}))
	tx, err := s.db.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE jobs SET n = 0 WHERE job = 2`) // whatever crits the messages rolled
	require.NoError(t, err)
	require.NoError(t, jobDone(tx, "b", game.JobRaidCrits, 1, t0))
	require.NoError(t, jobDone(tx, "bot", game.JobRaidCrits, 5, t0))
	require.NoError(t, jobDone(tx, "a", game.JobRaidCrits, 28, t0))
	require.NoError(t, tx.Commit())
	assert.False(t, bagHas(t, s, "b", "Artefact Chest"), "not done yet: 29")
	tx, err = s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, jobDone(tx, "b", game.JobRaidCrits, 1, t0))
	require.NoError(t, tx.Commit())
	assert.True(t, bagHas(t, s, "a", "Artefact Chest") && bagHas(t, s, "a", "Red Key") && bagHas(t, s, "a", "Legendary Crate"))
	assert.True(t, bagHas(t, s, "b", "Artefact Chest"), "everyone who helped")
	assert.False(t, bagHas(t, s, "bot", "Artefact Chest"), "bots don't take jobs")
	st, err := s.State("b", t0)
	require.NoError(t, err)
	assert.Equal(t, 30, st.Me.Jobs[2].Total)
	assert.Equal(t, 2, st.Me.Jobs[2].Have)
	assert.True(t, st.Me.Jobs[2].Paid)
}
