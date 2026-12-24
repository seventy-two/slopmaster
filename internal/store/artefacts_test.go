package store

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestArtefactsHoldAdrenaline: a running artefact holds its cost of the bar,
// a knockout lets go of it, and an Hourglass carries the hold on with the
// artefacts it lengthens (18 Dec 2026, the user).
func TestArtefactsHoldAdrenaline(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	_, err := s.Use("a", give(t, s, "a", thing("shield")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("charm")), t0)
	require.NoError(t, err)
	assert.InDelta(t, 0, mine(t, s, "a").Adrenaline, 1e-9, "60 + 40 of 100")
	_, err = s.Use("a", give(t, s, "a", thing("booster")), t0)
	refused(t, err, "Booster needs 30 adrenaline and you have 0 free")

	// An Hourglass needs 80: not until the others end.
	hg := give(t, s, "a", thing("hourglass"))
	_, err = s.Use("a", hg, t0.Add(59*time.Minute))
	refused(t, err, "Hourglass needs 80")
	assert.InDelta(t, 100, mineAt(t, s, "a", t0.Add(61*time.Minute)).Adrenaline, 1e-9, "all back after an hour")

	// Knocked out: the hold goes with the artefacts.
	_, err = s.Use("a", give(t, s, "a", thing("venom")), t0.Add(2*time.Hour))
	require.NoError(t, err)
	require.NoError(t, setHP(s.db, "a", 0, t0.Add(2*time.Hour)))
	assert.InDelta(t, 100, mineAt(t, s, "a", t0.Add(2*time.Hour)).Adrenaline, 1e-9)
}

// TestHourglassHolds: an Hourglass lengthens the holds too, and holds its own
// cost until the last thing it lengthened ends.
func TestHourglassHolds(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy")) // a bar of 200
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	_, err := s.Use("a", give(t, s, "a", thing("charm")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("hourglass")), t0.Add(time.Minute))
	require.NoError(t, err)
	assert.InDelta(t, 80, mineAt(t, s, "a", t0.Add(time.Minute)).Adrenaline, 1e-9, "40 + 80 held")
	assert.InDelta(t, 80, mineAt(t, s, "a", t0.Add(80*time.Minute)).Adrenaline, 1e-9, "the charm runs 90 minutes now, and both hold on")
	assert.InDelta(t, 200, mineAt(t, s, "a", t0.Add(91*time.Minute)).Adrenaline, 1e-9)
}

// TestEnergyRaisesTheCap: five Energy power-ups fill adrenaline twice as
// fast and hold 200.
func TestEnergyRaisesTheCap(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 150)}, ingest.Cursor{}))
	me := mine(t, s, "a")
	assert.InDelta(t, 200, me.Adrenaline, 1e-9, "the whole bar is free")
	assert.InDelta(t, 200, me.MaxAdrenaline, 1e-9)

	// Quad Damage needs 150: fine with Energy, but not without.
	qd := give(t, s, "a", thing("qd"))
	msg, err := s.Use("a", qd, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "Quad Damage! Your messages do 4× damage")
	assert.Equal(t, 4, mine(t, s, "a").Boost)
	assert.InDelta(t, 50, mine(t, s, "a").Adrenaline, 1e-9, "Quad Damage holds 150 of 200")

	give(t, s, "b", thing("qd"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(100, "b", 290)}, ingest.Cursor{}))
	for _, it := range mine(t, s, "b").Items {
		if it.Thing == "qd" {
			assert.Equal(t, "Not enough adrenaline", it.Why)
		}
	}
}

// TestWeakerDamageArtefactRefused: Double Damage can't replace Quad Damage.
func TestWeakerDamageArtefactRefused(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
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
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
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

// TestFocusAndDeadeyeActivate: both crit artefacts start their effect (they
// once fell through to "Nothing happens.").
func TestFocusAndDeadeyeActivate(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var hits []ingest.Hit
	for i := 1; i < 30; i++ {
		hits = append(hits, hit(uint64(i), "a", 290))
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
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

// TestDeactivate (20 Dec 2026): stopping a running artefact frees what it
// held at once, so the swap to a plainer gun goes through; nothing comes back.
func TestDeactivate(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy")) // a bar of 200
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	_, err := s.Use("a", give(t, s, "a", thing("td")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("charm")), t0)
	require.NoError(t, err) // 140 held
	plain := weapon(2, false)
	plain.Weapon.Identified = true
	id := give(t, s, "a", plain)
	_, err = s.Use("a", id, t0)
	refused(t, err, "stop it with the ×")

	_, err = s.Deactivate("a", game.EffectShield, t0)
	refused(t, err, "isn't running")
	msg, err := s.Deactivate("a", game.EffectDamage, t0)
	require.NoError(t, err)
	assert.Equal(t, "Stopped 3× damage. Its adrenaline is free again.", msg)
	_, err = s.Deactivate("a", game.EffectDamage, t0)
	refused(t, err, "no damage artefact running")
	_, err = s.Use("a", id, t0)
	require.NoError(t, err, "the Charm's 40 fits a bar of 100")
	me := mine(t, s, "a")
	assert.Equal(t, 1, me.Boost)
	assert.Len(t, me.Effects, 1)
}

func TestArtefactsAddUp(t *testing.T) {
	s := openTestStore(t)
	w := weapon(2, true, "energy", "energy", "energy", "energy", "energy")
	w.Weapon.Attr = game.AttrEnergy // a bar of 220: two Shields and two Double Damages
	wearNew(t, s, "a", w)
	var hits []ingest.Hit
	for i := 1; i < 40; i++ {
		hits = append(hits, hit(uint64(i), "a", 290))
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
	for range 2 {
		_, err := s.Use("a", give(t, s, "a", thing("shield")), t0)
		require.NoError(t, err)
	}
	fx, err := effects(s.db, "a", t0)
	require.NoError(t, err)
	assert.Equal(t, t0.Unix()+game.EffectMaxSeconds, fx[game.EffectShield], "two hours at most")

	var more []ingest.Hit
	for i := 100; i < 140; i++ {
		more = append(more, hit(uint64(i), "a", 290))
	}
	require.NoError(t, s.Apply(more, ingest.Cursor{}))
	_, err = s.Use("a", give(t, s, "a", thing("dd")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("dd")), t0)
	require.NoError(t, err)
	assert.Equal(t, int64(game.EffectMaxSeconds), mine(t, s, "a").BoostLeft, "the same damage artefact adds its hour")

	at := t0.Add(time.Hour)
	_, err = s.Use("a", give(t, s, "a", thing("hourglass")), at)
	require.NoError(t, err)
	fx, err = effects(s.db, "a", at)
	require.NoError(t, err)
	assert.Equal(t, t0.Unix()+game.EffectMaxSeconds+game.HourglassSeconds, fx[game.EffectShield])

	s2 := openTestStore(t)
	require.NoError(t, s2.Apply([]ingest.Hit{hit(1, "b", 290), hit(2, "b", 290), hit(3, "b", 290), hit(4, "b", 290), hit(5, "b", 290), hit(6, "b", 290)}, ingest.Cursor{}))
	_, err = s2.Use("b", give(t, s2, "b", thing("hourglass")), t0)
	assert.ErrorContains(t, err, "no artefacts running")
}

// TestEndedHoldsAreCleared (B7): starting an artefact clears the player's
// holds that have ended.
func TestEndedHoldsAreCleared(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	_, err := s.Use("a", give(t, s, "a", thing("charm")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("booster")), t0.Add(2*time.Hour))
	require.NoError(t, err)
	var n int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM reserves WHERE user = 'a'`).Scan(&n))
	assert.Equal(t, 1, n, "only the Booster's")
}

func TestArtefacts(t *testing.T) {
	s := openTestStore(t)
	dd := give(t, s, "a", thing("dd"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "a", 750)}, ingest.Cursor{}))
	assert.InDelta(t, 100, mine(t, s, "a").Adrenaline, 1e-9, "chat doesn't fill it; the bar starts free")
	msg, err := s.Use("a", dd, t0)
	require.NoError(t, err)
	assert.Equal(t, "Double Damage! Your messages do 2× damage for the next 60 minutes.", msg)
	me := mine(t, s, "a")
	assert.Equal(t, 2, me.Boost)
	assert.Equal(t, int64(3600), me.BoostLeft)
	assert.InDelta(t, 50, me.Adrenaline, 1e-9, "Double Damage holds 50 while it runs")
	assert.InDelta(t, 100, mineAt(t, s, "a", t0.Add(61*time.Minute)).Adrenaline, 1e-9, "and lets go when it ends")

	h := hit(3, "a", 100)
	h.MsgID = 1003 // doesn't crit (checked)
	h.At = t0.Add(time.Minute)
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	st, _ := s.State("a", t0)
	require.False(t, st.Hits[0].Crit)
	assert.Equal(t, int64(200), st.Hits[0].Raid)
	assert.Equal(t, 2, st.Players[0].Boosted)

	h.MsgID, h.At = 1005, t0.Add(61*time.Minute)
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	st, _ = s.State("a", t0.Add(61*time.Minute))
	require.False(t, st.Hits[0].Crit)
	assert.Equal(t, int64(100), st.Hits[0].Raid, "worn off")
	assert.Equal(t, 1, st.Me.Boost)
}

// TestDeadeyeCritsHarder (24 Dec 2026): Deadeye makes every message crit and
// adds to the crits' size, so x3 on a plain gun, not x2.
func TestDeadeyeCritsHarder(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy")) // a bar of 200
	_, err := s.db.Exec(`UPDATE users SET adrenaline = 200 WHERE id = 'a'`)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("deadeye")), t0)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 100)}, ingest.Cursor{}))
	assert.Equal(t, int64(300), ledgerN(t, s, "a", "raid:direct")+ledgerN(t, s, "a", "raid:crit"))
}
