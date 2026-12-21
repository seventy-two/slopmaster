package store

import (
	"math/rand/v2"
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRaidPostsEveryFifth: only every fifth raid boss's kill is posted to
// Discord (18 Dec 2026, the user).
func TestRaidPostsEveryFifth(t *testing.T) {
	s := openTestStore(t)
	game.RaidPostEvery = 5
	defer func() { game.RaidPostEvery = 1 }()
	posted := 0
	for i := range 5 {
		_, _, b, err := currentRaid(s.db)
		require.NoError(t, err)
		require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(100+i), "a", 1)}, ingest.Cursor{}))
		tx, err := s.db.Begin()
		require.NoError(t, err)
		require.NoError(t, dealRaid(tx, "a", b.HP, rand.New(rand.NewPCG(1, uint64(i))), t0))
		require.NoError(t, tx.Commit())
		ann, err := s.Announcements(0)
		require.NoError(t, err)
		posted = 0
		for _, k := range ann {
			if k.Kind == "raid" {
				posted++
			}
		}
		if i < 4 {
			assert.Zero(t, posted, "raid boss %d isn't posted", i+1)
		}
	}
	assert.Equal(t, 1, posted, "the fifth is")
}

func TestQuietPlayersArentPosted(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	require.NoError(t, setHP(s.db, "a", 1, t0))
	tx, _ := s.db.Begin()
	_, _, boss, _ := currentRaid(tx)
	require.NoError(t, bossAttack(tx, 0, boss, 1, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	assert.True(t, vitalsAt(t, s, "a", t0).out)
	news, err := s.News(0)
	require.NoError(t, err)
	assert.Empty(t, news, "never opened the page: not named in Discord")
	es := eventsOf(t, s)
	assert.Equal(t, "☠️ Name a knocked out", es[len(es)-1].Short, "but the page shows it")
}

func TestLadderKillsAreNeverAnnounced(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Ann"))
	tx, err := s.db.Begin()
	require.NoError(t, err)
	p := player{id: "a", name: "Ann", ladder: 5}
	for seed := uint64(1); seed <= 3000; seed++ {
		require.NoError(t, killLadder(tx, p, game.Ladder(5, game.WallStart), rand.New(rand.NewPCG(seed, 1)), t0))
	}
	require.NoError(t, tx.Commit())

	all, err := s.kills(`ORDER BY k.id`)
	require.NoError(t, err)
	ann, err := s.kills(`WHERE k.announce = 1 ORDER BY k.id`) // Announcements pages by 20
	require.NoError(t, err)
	announced := map[int64]bool{}
	for _, k := range ann {
		announced[k.ID] = true
	}
	notable := 0
	for _, k := range all {
		for _, d := range k.Drops {
			if d.Notable {
				notable++
			}
			assert.NotEmpty(t, d.RarityName)
			assert.Regexp(t, `^#[0-9a-f]{6}$`, d.Color)
		}
		assert.False(t, announced[k.ID], "kill %d: %+v", k.ID, k.Drops)
	}
	assert.Positive(t, notable, "even with Mythic+ drops among them")
	assert.Empty(t, ann)
}
