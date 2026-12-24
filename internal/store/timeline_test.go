package store

import (
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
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
	require.NoError(t, addEvent(s.db, "exchange", "Ann bought Bob's Crit.", false, at(2)))
	require.NoError(t, addEvent(s.db, "exchange", "Annabel bought Bob's Crit.", false, at(3)))
	// With `who`, by ID.
	require.NoError(t, addEvent(s.db, "exchange", "Someone bought your Crit.", false, at(4), "a", "c"))
	require.NoError(t, addEvent(s.db, "exchange", "Bob bought Ann's Crit.", false, at(5), "b"))
	// Raid news stays out.
	require.NoError(t, addEvent(s.db, "attack", "Boss hits back at Ann.", false, at(6), "a"))

	tl, err := s.Timeline("a", 100)
	require.NoError(t, err)
	require.Len(t, tl.Entries, 3)
	assert.False(t, tl.More)
	assert.Equal(t, "Someone bought your Crit.", tl.Entries[0].Event.Text)
	assert.Equal(t, "Ann bought Bob's Crit.", tl.Entries[1].Event.Text)
	assert.Equal(t, "a lucky find", tl.Entries[2].Source)
	require.Len(t, tl.Entries[2].Drops, 1)
	assert.Equal(t, 1, tl.Entries[2].Drops[0].N)
	assert.Equal(t, "damage", tl.Entries[2].Drops[0].Thing)

	tl, err = s.Timeline("a", 2)
	require.NoError(t, err)
	assert.Len(t, tl.Entries, 2)
	assert.True(t, tl.More)
}

// TestDropPicture: a drop's name is enough to find its picture.
func TestDropPicture(t *testing.T) {
	for _, g := range game.Guns {
		w := weapon(3, true)
		w.Weapon.Gun = g
		for _, known := range []bool{false, true} {
			w.Weapon.Identified = known
			d := DropCount{Kind: game.KindWeapon, Item: w.Name()}
			d.picture()
			assert.Equal(t, g, d.Gun, d.Item)
		}
	}
	for id, th := range game.Things {
		d := DropCount{Kind: th.Kind, Item: th.Name}
		d.picture()
		assert.Equal(t, th.Name, game.Things[d.Thing].Name, id)
	}
}

// TestTimelineHours: raid damage adds up by the clock hour, every kind of
// hit in it, and outlives the pruned hits.
func TestTimelineHours(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Ann"))
	h0 := t0.Truncate(time.Hour).Unix()
	for _, h := range []struct {
		user, kind string
		raid, crit int
		at         int64
	}{{"a", "hit", 100, 1, h0}, {"a", "poison", 30, 0, h0 + 3599}, {"a", "hit", 7, 0, h0 + 3600}, {"b", "hit", 999, 0, h0}} {
		_, err := s.db.Exec(`INSERT INTO hits (user, name, raid, ladder, crit, kind, at) VALUES (?, '', ?, 5, ?, ?, ?)`, h.user, h.raid, h.crit, h.kind, h.at)
		require.NoError(t, err)
	}
	_, err := s.db.Exec(`DELETE FROM hits`)
	require.NoError(t, err)
	tl, err := s.Timeline("a", 100)
	require.NoError(t, err)
	require.Len(t, tl.Entries, 2)
	assert.Equal(t, TimelineHour{From: h0 + 3600, Raid: 7, Msgs: 1}, *tl.Entries[0].Hour)
	assert.Equal(t, TimelineHour{From: h0, Raid: 130, Msgs: 1, Crits: 1}, *tl.Entries[1].Hour)
}

// TestTimelineKills: a raid kill carries exactly what the player got from it.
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
			assert.NotEmpty(t, e.Drops)
		}
	}
	assert.Equal(t, 1, raids)
	assert.Equal(t, want, got, "every drop")

	tl, err = s.Timeline("b", 100)
	require.NoError(t, err)
	assert.Empty(t, tl.Entries, "Bob did nothing")
}
