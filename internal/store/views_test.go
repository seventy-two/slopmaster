package store

import (
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRosterLook(t *testing.T) {
	s3Roster(t, `{"id":"yuki","name":"Yuki Permafrost","title":"The Ice Empress","colour":"#8fdcff",
		"blurb":"Leaves everyone on read.","history":"Froze a kingdom.","lines":["Seen. 3:02 a.m."],"verbs":["freezes %s solid","ices"]}`)
	b := game.Raid(0)
	assert.Equal(t, "The Ice Empress", b.Look.Title)
	v := bossView(0, b, 0)
	assert.Equal(t, "The Ice Empress", v.Title)
	assert.Equal(t, "#8fdcff", v.Colour)
	assert.Equal(t, []string{"Seen. 3:02 a.m."}, v.Lines)
	assert.Equal(t, "Froze a kingdom.", v.History)
	assert.Equal(t, "freezes zed solid", b.Look.KnockLine(0, knockVerbs, "zed"))
	assert.Equal(t, "ices zed", b.Look.KnockLine(1, knockVerbs, "zed"))
	assert.Equal(t, "freezes zed solid", b.Look.KnockLine(4, knockVerbs, "zed"), "wraps round her own verbs")
}

func TestRosterLookOptional(t *testing.T) {
	s3Roster(t, `{"id":"a","name":"Alpha"}`)
	b := game.Ladder(0, game.WallStart)
	assert.Equal(t, game.Look{}, b.Look)
	assert.Equal(t, knockVerbs[2]+" zed", b.Look.KnockLine(2, knockVerbs, "zed"), "Season 2's verbs without her own")
	assert.Equal(t, "", b.Look.Line(7))
	assert.Equal(t, "", taunt(b, 0, 1))
}

func TestBossViewTraits(t *testing.T) {
	b := game.Raid(0)
	b.Traits = game.Traits{Weak: []game.Trait{game.TraitCrit}, Resist: []game.Trait{game.TraitPoison, game.TraitEcho}}
	v := bossView(0, b, 0)
	assert.Equal(t, []game.Trait{game.TraitCrit}, v.Weak)
	assert.Equal(t, []game.Trait{game.TraitPoison, game.TraitEcho}, v.Resist)
}

func TestMeRaidKills(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 5)}, ingest.Cursor{}))
	st, err := s.State("a", t0)
	require.NoError(t, err)
	assert.Zero(t, st.Me.RaidKills)
	killRaidNow(t, s, "a")
	st, err = s.State("a", t0)
	require.NoError(t, err)
	assert.Equal(t, 1, st.Me.RaidKills, "a raid boss they hit that died")
}

func TestPetItemsShowTheirSprite(t *testing.T) {
	defer func() { PetSprite = func(string) string { return "" } }()
	PetSprite = func(id string) string { return "/bosses/" + id + ".png" }
	s := openTestStore(t)
	give(t, s, "a", game.PetOf(&game.PetDef{ID: "pet-bush", Name: "Bush's WMD"}))
	me := mine(t, s, "a")
	require.Len(t, me.Items, 1)
	assert.Equal(t, "Bush's WMD", me.Items[0].Name)
	assert.Equal(t, "/bosses/pet-bush.png", me.Items[0].Sprite)
	assert.Equal(t, "Wear", me.Items[0].Action)
}

func TestLuckyFindsOnYouPanel(t *testing.T) {
	s := openTestStore(t)
	w := weapon(10, true, "lucky", "lucky", "lucky", "superlucky")
	w.Weapon.Attr = game.AttrLucky // +5% a message, +6% from power-ups: about 1 in 9
	id := give(t, s, "a", w)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)

	var hits []ingest.Hit
	for i := range 100 {
		h := hit(uint64(2000+i), "a", 5)
		h.At = t0.Add(time.Duration(i) * time.Second)
		hits = append(hits, h)
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))

	var lucky int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE user = 'a' AND source = 'a lucky find'`).Scan(&lucky))
	require.Positive(t, lucky, "some messages found something")
	st, err := s.State("a", t0.Add(2*time.Minute))
	require.NoError(t, err)
	assert.Len(t, st.Me.Finds, min(lucky, 20), "every find shows (up to 20)")
	assert.NotEmpty(t, st.Me.Finds[0].Name)
	assert.GreaterOrEqual(t, st.Me.Finds[0].At, st.Me.Finds[len(st.Me.Finds)-1].At, "newest first")

	// Half an hour on, they've dropped off the panel (but stay in the bag).
	st, err = s.State("a", t0.Add(32*time.Minute))
	require.NoError(t, err)
	assert.Empty(t, st.Me.Finds)
}
