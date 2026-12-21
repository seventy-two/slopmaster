package store

import (
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRaidAwards (M2): a raid kill names First Blood, Chatterbox, Head Shot,
// Medic and Punching Bag, each an extra drop; bots win none.
func TestRaidAwards(t *testing.T) {
	assert.Empty(t, raidAwards(nil))
	got := raidAwards([]fighter{
		{id: "a", name: "A", dmg: 900, best: 500, msgs: 3, sweeps: 2},
		{id: "b", name: "B", dmg: 100, best: 600, msgs: 3, first: true, revives: 1},
	})
	assert.Equal(t, []Award{
		{AwardFirstBlood, "B", "b"}, {AwardChatterbox, "A", "a"}, {AwardHeadShot, "B", "b"},
		{AwardMedic, "B", "b"}, {AwardPunchingBag, "A", "a"},
	}, got, "ties go to the bigger damage; none for nothing")

	s := openTestStore(t)
	bot := hit(1, "bot", 10)
	bot.Bot = true
	require.NoError(t, s.Apply([]ingest.Hit{bot, hit(2, "a", 10), hit(3, "a", 10), hit(4, "a", 10), hit(5, "b", game.RaidBaseHP)}, ingest.Cursor{}))
	ks, err := s.kills(`WHERE k.kind = 'raid'`)
	require.NoError(t, err)
	require.Len(t, ks, 1)
	names := map[string]string{}
	for _, a := range ks[0].Awards {
		names[a.Award] = a.Name
	}
	assert.Equal(t, map[string]string{AwardFirstBlood: "Name a", AwardChatterbox: "Name a", AwardHeadShot: "Name b"}, names,
		"the bot hit first, but bots win nothing")
	drops := map[string]int{}
	for _, d := range ks[0].Drops {
		drops[d.Name]++
	}
	// A weapon and two to four extras each, b one more as the Finisher, plus the awards.
	assert.GreaterOrEqual(t, drops["Name a"], 1+2+2)
	assert.GreaterOrEqual(t, drops["Name b"], 1+2+1+1)
}

// TestMedicAndPunchingBag (M2): revives and the boss's attacks taken are
// counted on the raid fight, and the kill names them.
func TestMedicAndPunchingBag(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50), hit(2, "b", 50)}, ingest.Cursor{}))
	require.NoError(t, setHP(s.db, "a", 0, t0))
	give(t, s, "b", thing("medkit"))
	_, err := s.Revive("b", "a", t0)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "a", 600)}, ingest.Cursor{})) // past 90%: an attack on both
	var sweeps, revives int
	require.NoError(t, s.db.QueryRow(`SELECT sweeps FROM raid_dmg WHERE raid = 0 AND user = 'a'`).Scan(&sweeps))
	require.NoError(t, s.db.QueryRow(`SELECT revives FROM raid_dmg WHERE raid = 0 AND user = 'b'`).Scan(&revives))
	assert.Equal(t, 1, sweeps)
	assert.Equal(t, 1, revives)
	require.NoError(t, s.Apply([]ingest.Hit{hit(4, "a", game.RaidBaseHP)}, ingest.Cursor{}))
	ks, err := s.kills(`WHERE k.kind = 'raid'`)
	require.NoError(t, err)
	require.Len(t, ks, 1)
	names := map[string]string{}
	for _, a := range ks[0].Awards {
		names[a.Award] = a.Name
	}
	assert.Equal(t, "Name b", names[AwardMedic])
	assert.Equal(t, "Name a", names[AwardPunchingBag], "both took one; a did more damage")
}
