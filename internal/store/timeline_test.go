package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTimeline: a player's own kills, drops and events, newest first, with
// nobody else's, and drops stay after the item is gone.
func TestTimeline(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Ann"))
	require.NoError(t, s.TouchUser("b", "Annabel"))
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }

	id, err := addItem(s.db, "a", thing("damage"), "a lucky find", at(1))
	require.NoError(t, err)
	require.NoError(t, deleteItem(s.db, id))
	_, err = addItem(s.db, "b", thing("damage"), "a lucky find", at(1))
	require.NoError(t, err)
	_, err = putItem(s.db, "a", thing("crit"), ExchangeSource, at(1))
	require.NoError(t, err)
	// Before `who`: named in the text, but not as part of another name.
	require.NoError(t, addEvent(s.db, "knockout", "Boss lays out Ann and Bob.", false, at(2)))
	require.NoError(t, addEvent(s.db, "knockout", "Boss lays out Annabel.", false, at(3)))
	// With `who`, by ID, even when the text only counts players.
	require.NoError(t, addEvent(s.db, "attack", "Boss hits back at 2 players.", false, at(4), "a", "c"))
	require.NoError(t, addEvent(s.db, "attack", "Boss hits back at Ann's friend.", false, at(5), "b"))

	tl, err := s.Timeline("a", 100)
	require.NoError(t, err)
	require.Len(t, tl.Entries, 3)
	assert.False(t, tl.More)
	assert.Equal(t, "Boss hits back at 2 players.", tl.Entries[0].Event.Text)
	assert.Equal(t, "Boss lays out Ann and Bob.", tl.Entries[1].Event.Text)
	assert.Equal(t, "a lucky find", tl.Entries[2].Source)
	require.Len(t, tl.Entries[2].Drops, 1)
	assert.Equal(t, 1, tl.Entries[2].Drops[0].N)

	tl, err = s.Timeline("a", 2)
	require.NoError(t, err)
	assert.Len(t, tl.Entries, 2)
	assert.True(t, tl.More)
}

// TestTimelineKills: a raid kill carries the player's damage and exactly
// what they got from it.
func TestTimelineKills(t *testing.T) {
	s := openTestStore(t)
	oldRaid(t, s)
	killRaidNow(t, s, "a")
	require.NoError(t, s.TouchUser("b", "Bob"))

	var want int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE user = 'a'`).Scan(&want))
	tl, err := s.Timeline("a", 100)
	require.NoError(t, err)
	got := 0
	raids := 0
	for _, e := range tl.Entries {
		for _, d := range e.Drops {
			got += d.N
		}
		if e.Kill != nil && e.Kill.Kind == "raid" {
			raids++
			assert.Positive(t, e.Kill.Dmg)
			assert.NotEmpty(t, e.Drops)
		}
	}
	assert.Equal(t, 1, raids)
	assert.Equal(t, want, got, "every drop")

	tl, err = s.Timeline("b", 100)
	require.NoError(t, err)
	assert.Empty(t, tl.Entries, "Bob did nothing")
}
