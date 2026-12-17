package main

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEnergyRaisesTheCap: five Energy power-ups fill adrenaline twice as
// fast and hold 200.
func TestEnergyRaisesTheCap(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 150)}, Cursor{}))
	me := mine(t, s, "a")
	assert.InDelta(t, 20, me.Adrenaline, 1e-9, "150 characters: 10 adrenaline, doubled")
	assert.InDelta(t, 200, me.MaxAdrenaline, 1e-9)
	var hits []Hit
	for i := 2; i < 30; i++ {
		hits = append(hits, hit(uint64(i), "a", 290))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	assert.InDelta(t, 200, mine(t, s, "a").Adrenaline, 1e-9)

	// Quad Damage needs 150: fine with Energy, but not without.
	qd := give(t, s, "a", thing("qd"))
	msg, err := s.Use("a", qd, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "Quad Damage! Your messages do 4× damage")
	assert.Equal(t, 4, mine(t, s, "a").Boost)

	give(t, s, "b", thing("qd"))
	require.NoError(t, s.Apply([]Hit{hit(100, "b", 290)}, Cursor{}))
	for _, it := range mine(t, s, "b").Items {
		if it.Thing == "qd" {
			assert.Equal(t, "Not enough adrenaline", it.Why)
		}
	}
}

// TestShieldBlocksAnAttack: a Shield blocks every raid attack while it lasts.
func TestShieldBlocksAnAttack(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 100), hit(2, "b", 100)}, Cursor{}))
	require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
	tx, err := s.db.Begin()
	require.NoError(t, err)
	idx, _, boss, err := currentRaid(tx)
	require.NoError(t, err)
	require.NoError(t, bossAttack(tx, idx, boss, 1, nil, t0))
	require.NoError(t, bossAttack(tx, idx, boss, 2, nil, t0))
	require.NoError(t, tx.Commit())
	es := eventsOf(t, s)
	require.Len(t, es, 2)
	assert.Contains(t, es[0].Text, "25% of the HP of Name b. Name a blocked it with a Shield.")
	assert.Contains(t, []string{es[0].Short, es[1].Short}, "90%: 25% HP off Name b (Name a blocked)", "the feed's short form")
	assert.Contains(t, es[1].Text, "Name a blocked it with a Shield.")
	assert.Equal(t, 100.0, vitalsAt(t, s, "a", t0).hp, "both attacks blocked")
	assert.Equal(t, 48.0, vitalsAt(t, s, "b", t0).hp, "25% then 27% of 100")

	// An hour later it has worn off.
	later := t0.Add(61 * time.Minute)
	tx, err = s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, bossAttack(tx, idx, boss, 3, nil, later))
	require.NoError(t, tx.Commit())
	assert.Equal(t, 71.0, vitalsAt(t, s, "a", later).hp, "29% at the third")
}

// TestWeakerDamageArtefactRefused: Double Damage can't replace Quad Damage.
func TestWeakerDamageArtefactRefused(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
	_, err := s.db.Exec(`UPDATE users SET adrenaline = 100, boost = 4, boost_until = ? WHERE id = 'a'`, t0.Add(30*time.Minute).Unix())
	require.NoError(t, err)
	dd := give(t, s, "a", thing("dd"))
	_, err = s.Use("a", dd, t0)
	refused(t, err, "Your 4× damage is still running for 30 more minutes; Double Damage would weaken it.")
	// Once it has run out, it's fine.
	_, err = s.Use("a", dd, t0.Add(31*time.Minute))
	require.NoError(t, err)
}

// TestBoosterHealsAndSpeedsHealing: back to full, then healing ×3.
func TestBoosterHealsAndSpeedsHealing(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
	var msg string
	_, err := s.db.Exec(`UPDATE users SET adrenaline = 30 WHERE id = 'a'`)
	require.NoError(t, err)
	require.NoError(t, setHP(s.db, "a", 10, t0))
	id := give(t, s, "a", thing("booster"))
	msg, err = s.Use("a", id, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "Back to full HP")
	assert.Equal(t, 100.0, vitalsAt(t, s, "a", t0).hp)
	require.NoError(t, setHP(s.db, "a", 10, t0.Add(time.Minute)))
	// 9 minutes of a 3-hour regen, tripled: 15% of 100 HP.
	assert.InDelta(t, 25, vitalsAt(t, s, "a", t0.Add(10*time.Minute)).hp, 0.01)
	// Once it ends (after an hour), plain healing: 9 minutes is 5%.
	require.NoError(t, setHP(s.db, "a", 10, t0.Add(61*time.Minute)))
	assert.InDelta(t, 15, vitalsAt(t, s, "a", t0.Add(70*time.Minute)).hp, 0.01, "plain healing once it ends")
}

// TestEffectsInMessages: Lucky Charm, Venom, Vorpal Edge, Midas and Echo
// change what messages do, and show on the You panel.
func TestEffectsInMessages(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	// The Shield keeps the raid boss's attacks off: a knockout would end them all.
	for _, e := range []game.Effect{game.EffectMidas, game.EffectEcho, game.EffectVorpal, game.EffectShield} {
		require.NoError(t, startEffect(s.db, "a", e, t0))
	}
	var hits []Hit
	for i := 1; i <= 400; i++ {
		hits = append(hits, hit(uint64(i), "a", 25))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	me := mine(t, s, "a")
	assert.Equal(t, int64(800), me.Slopcoin, "2 slopcoin a 25-character message")
	assert.Len(t, me.Effects, 4)
	var echoes, vorpals int
	rows, err := s.db.Query(`SELECT special, vorpal FROM hits WHERE kind = 'hit'`)
	require.NoError(t, err)
	for rows.Next() {
		var sp string
		var v bool
		require.NoError(t, rows.Scan(&sp, &v))
		for _, x := range strings.Split(sp, ",") {
			if x == "echo" {
				echoes++
			}
		}
		if v {
			vorpals++
		}
	}
	require.NoError(t, rows.Err())
	// The newest 200 hits: about one echo a message (0.5 + 0.25 + ...).
	assert.InDelta(t, 200, echoes, 60)
	assert.Positive(t, vorpals, "2% a message: about 4 in 200")

	// Worn off after an hour.
	h := hit(1000, "a", 25)
	h.At = t0.Add(61 * time.Minute)
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	assert.Equal(t, int64(800), mine(t, s, "a").Slopcoin)
}

// TestPadding: a short message counts as 20 characters, but weaknesses see
// its real length.
func TestPadding(t *testing.T) {
	lo := game.Loadout{MinChars: game.PaddingChars}
	d, _ := game.Damage(game.Msg{Chars: 3}, lo, 1, 1, 1)
	assert.Equal(t, int64(20), d)
	d, _ = game.Damage(game.Msg{Chars: 50}, lo, 1, 1, 1)
	assert.Equal(t, int64(50), d)
}

// TestArtefactDrops: chests and loose drops roll the new artefacts.
func TestArtefactDrops(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		seen[game.OpenChest(r, "artchest", 1, 0)[0].Thing] = true
	}
	for _, id := range []string{"dd", "td", "qd", "charm", "shield", "booster", "venom", "vedge", "midas", "echo"} {
		assert.True(t, seen[id], id)
	}
	var loose int
	for i := 0; i < 30000; i++ {
		if game.RollExtra(r, true, false).Kind == game.KindArtefact {
			loose++
		}
	}
	assert.InDelta(t, 1000, loose, 150, "about 1 extra in 30")
}

// TestArtefactSpelling: migration 13 moves stored "artifact" items to
// "artefact".
func TestArtefactSpelling(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	old := "arti" + "fact"
	_, err := s.db.Exec(`INSERT INTO items (user, slot, rarity, name, affixes, kind, data, source, at) VALUES ('a', '', 0, 'Double Damage', '[]', ?, ?, 'test', 0)`,
		old, `{"id":0,"kind":"`+old+`","thing":"dd"}`)
	require.NoError(t, err)
	_, err = s.db.Exec(migrations[12]) // migration 13
	require.NoError(t, err)
	me := mine(t, s, "a")
	require.Len(t, me.Items, 1)
	assert.Equal(t, game.KindArtefact, me.Items[0].Kind)
	assert.Equal(t, "Activate", me.Items[0].Action)
}

// TestCritUniquesInHits: with Deadeye every message crits, so Critical Echo
// echoes every one and Chain Crit chains about half of them.
func TestCritUniquesInHits(t *testing.T) {
	s := openTestStore(t)
	it := weapon(0, true)
	it.Rarity = game.Ultimate
	it.Weapon.Uniques = []string{"chaincrit", "critecho"}
	id := give(t, s, "a", it)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	for _, e := range []game.Effect{game.EffectDeadeye, game.EffectShield} {
		require.NoError(t, startEffect(s.db, "a", e, t0))
	}
	var hits []Hit
	for i := 1; i <= 200; i++ {
		hits = append(hits, hit(uint64(i), "a", 25))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	var n, crits, echoes, chains int
	rows, err := s.db.Query(`SELECT crit, special FROM hits WHERE kind = 'hit'`)
	require.NoError(t, err)
	for rows.Next() {
		var c bool
		var sp string
		require.NoError(t, rows.Scan(&c, &sp))
		n++
		if c {
			crits++
		}
		for _, x := range strings.Split(sp, ",") {
			switch x {
			case "echo":
				echoes++
			case "chain":
				chains++
			}
		}
	}
	require.NoError(t, rows.Err())
	require.Positive(t, crits)
	assert.Equal(t, n, crits, "Deadeye: every message crits")
	assert.Equal(t, crits, echoes, "Critical Echo on every crit")
	assert.InDelta(t, crits, chains, float64(crits)/2, "Chain Crit: 0.5+0.25+0.125 a crit")
}

// TestFocusAndDeadeyeActivate: both crit artefacts start their effect (they
// once fell through to "Nothing happens.").
func TestFocusAndDeadeyeActivate(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var hits []Hit
	for i := 1; i < 30; i++ {
		hits = append(hits, hit(uint64(i), "a", 290))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	fo := give(t, s, "a", thing("focus"))
	msg, err := s.Use("a", fo, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "4× your crit chance")
	de := give(t, s, "a", thing("deadeye"))
	msg, err = s.Use("a", de, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "Every message crits")
	assert.Len(t, mine(t, s, "a").Effects, 2)
}
