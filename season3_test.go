package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// s3Roster loads a one-boss Season 3 style roster for a test.
func s3Roster(t *testing.T, boss string) {
	t.Helper()
	t.Cleanup(func() { game.SetRoster(game.DefaultRoster) })
	path := filepath.Join(t.TempDir(), "roster.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"pool":[`+boss+`]}`), 0o644))
	require.NoError(t, loadRoster(path))
}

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

func TestKnockoutUsesHerVerbAndTaunt(t *testing.T) {
	s3Roster(t, `{"id":"yuki","name":"Yuki","lines":["Chill."],"verbs":["freezes %s solid"]}`)
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50), hit(2, "b", 50)}, Cursor{}))
	require.NoError(t, setHP(s.db, "a", 10, t0))
	require.NoError(t, s.Apply([]Hit{hit(3, "b", 400)}, Cursor{}))
	es := eventsOf(t, s)
	require.Len(t, es, 2)
	assert.Equal(t, `Yuki hits back at 90%: 25% of the HP of 2 players. "Chill."`, es[0].Text)
	assert.Equal(t, `☠️ Yuki freezes Name a solid. "Chill."`, es[1].Text)
}

func TestCastMetAndKills(t *testing.T) {
	s3Roster(t, `{"id":"rei","name":"Rei","title":"The Steel Shogun","colour":"#e0344a"},{"id":"yuki","name":"Yuki"},{"id":"mimi","name":"Mimi"},{"id":"luna","name":"Luna"}`)
	s := openTestStore(t)
	// Boss 1 on the ladder has 200 HP: a long message kills it.
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 250)}, Cursor{}))
	cast, err := s.Cast("a", t0)
	require.NoError(t, err)
	require.Len(t, cast, 4)
	assert.Equal(t, "The Steel Shogun", cast[0].Title)
	byID := map[string]CastView{}
	for _, c := range cast {
		byID[c.ID] = c
	}
	first, now, raid := game.Ladder(0, 0).ID, game.Ladder(1, 0).ID, game.Raid(0).ID
	assert.True(t, byID[first].Met)
	assert.True(t, byID[now].Met, "the boss they're on")
	assert.True(t, byID[raid].Met, "the raid boss they hit")
	assert.Equal(t, 1, byID[first].Kills, "one ladder kill")
	met := 0
	for _, c := range cast {
		if c.Met {
			met++
			assert.Zero(t, c.Next)
		} else {
			assert.Greater(t, c.Next, 2, "where they'll meet her")
			assert.Equal(t, c.ID, game.Ladder(c.Next-1, 0).ID)
		}
	}
	assert.Less(t, met, 4)

	guest, err := s.Cast("", t0)
	require.NoError(t, err)
	for _, c := range guest {
		assert.Zero(t, c.Kills, "no kills logged out")
		assert.Zero(t, c.Next)
	}
}

func TestSeasonData(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 100), hit(2, "b", 50)}, Cursor{}))
	sv, err := s.SeasonData("a", t0)
	require.NoError(t, err)
	assert.Equal(t, game.Season, sv.Season)
	require.Len(t, sv.Board, 2)
	for _, r := range sv.Board {
		assert.Equal(t, r.Name == "Name a", r.Me)
		assert.Equal(t, 1, r.Level)
	}
	require.NotNil(t, sv.Ledger)
	assert.Equal(t, int64(2), sv.Ledger.Msgs)
	assert.NotEmpty(t, sv.Ledger.Sources)
	assert.NotEmpty(t, sv.Cast)
	assert.Empty(t, sv.Past)

	for _, sec := range Help() {
		assert.NotEqual(t, "seasons", sec.ID, "the season's numbers have their own tab")
	}
}

func TestForgeViewOdds(t *testing.T) {
	fv := forgeViews(true)
	require.Len(t, fv, len(game.ForgeRecipes))
	for i, f := range fv {
		assert.Equal(t, game.ForgeRecipes[i].Melt, f.Melt)
		assert.Greater(t, f.Rare, f.RareBase, "a rich chest's odds favour rare power-ups")
		assert.Less(t, f.Rare, 1.0)
	}
	assert.Greater(t, fv[1].Rare, fv[0].Rare)
}

func TestMeRaidKills(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 5)}, Cursor{}))
	st, err := s.State("a", t0)
	require.NoError(t, err)
	assert.Zero(t, st.Me.RaidKills)
	killRaidNow(t, s, "a")
	st, err = s.State("a", t0)
	require.NoError(t, err)
	assert.Equal(t, 1, st.Me.RaidKills, "a raid boss they hit that died")
}
