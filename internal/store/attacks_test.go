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

// TestShieldBlocksAnAttack: a Shield blocks every raid attack while it lasts.
func TestShieldBlocksAnAttack(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 100), hit(2, "b", 100)}, ingest.Cursor{}))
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

func TestRaidHitsBackEveryTenth(t *testing.T) {
	s := openTestStore(t)
	// Raid boss 1 has 5,000 HP: nothing at 499 damage, an attack at 500.
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 199), hit(2, "b", 100)}, ingest.Cursor{}))
	_, dmg, _, err := currentRaid(s.db)
	require.NoError(t, err)
	if dmg >= 500 { // crits
		t.Skip("crit rolled")
	}
	assert.Empty(t, eventsOf(t, s))
	assert.Equal(t, 100.0, vitalsAt(t, s, "b", t0).hp)

	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "c", 1+int(499-dmg))}, ingest.Cursor{}))
	es := eventsOf(t, s)
	require.Len(t, es, 1)
	assert.Equal(t, "attack", es[0].Kind)
	assert.Contains(t, es[0].Text, "hits back at 90%: 25% of the HP of 3 players")
	assert.Equal(t, 75.0, vitalsAt(t, s, "b", t0).hp, "everyone who hurt it, the newest hitter too")
	assert.Equal(t, 75.0, vitalsAt(t, s, "c", t0).hp)
	assert.InDelta(t, 90, vitalsAt(t, s, "b", t0.Add(game.RegenSeconds*15/100*time.Second)).hp, 0.5, "and it regenerates")
}

func TestKnockedOutPlayersCantHitTheRaid(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50), hit(2, "b", 50)}, ingest.Cursor{}))
	require.NoError(t, setHP(s.db, "a", 10, t0))
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "b", 400)}, ingest.Cursor{}))

	a := vitalsAt(t, s, "a", t0)
	assert.True(t, a.out)
	assert.Equal(t, int64(game.KnockoutSeconds), a.backIn)
	es := eventsOf(t, s)
	require.Len(t, es, 2)
	assert.Equal(t, "knockout", es[1].Kind)
	assert.Regexp(t, `^☠️ .+ Name a\.$`, es[1].Text)
	news, err := s.News(0)
	require.NoError(t, err)
	require.Empty(t, news, "knockouts aren't news for now (18 Dec 2026)")

	_, before, _, _ := currentRaid(s.db)
	st0, _ := s.State("a", t0)
	require.NoError(t, s.Apply([]ingest.Hit{hit(4, "a", 30)}, ingest.Cursor{}))
	_, after, _, _ := currentRaid(s.db)
	st1, _ := s.State("a", t0)
	assert.Equal(t, before, after, "the raid boss is out of reach")
	assert.Greater(t, st1.Me.Boss.Dmg, st0.Me.Boss.Dmg, "their own boss isn't")
	assert.True(t, st1.Me.Out)

	// It wears off, at full HP.
	later := t0.Add(game.KnockoutSeconds * time.Second)
	back := vitalsAt(t, s, "a", later)
	assert.False(t, back.out)
	assert.Equal(t, float64(back.max), back.hp)
	var dealt0, dealt1 int64
	require.NoError(t, s.db.QueryRow(`SELECT raid_dealt FROM users WHERE id = 'a'`).Scan(&dealt0))
	h := hit(5, "a", 100)
	h.At = later
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	require.NoError(t, s.db.QueryRow(`SELECT raid_dealt FROM users WHERE id = 'a'`).Scan(&dealt1))
	assert.Greater(t, dealt1, dealt0, "they hit the raid again")
}

func TestRaidKillBringsEveryoneBack(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	require.NoError(t, setHP(s.db, "a", 0, t0))
	require.NoError(t, s.Apply([]ingest.Hit{hit(2, "c", 50)}, ingest.Cursor{}))
	require.NoError(t, setHP(s.db, "c", 30, t0))
	_, _, boss, _ := currentRaid(s.db)
	// b kills it in one go: lots of attacks on the way, b's death included,
	// so b deals it all through a Vorpal-free cheat: damage straight in.
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, "b", "Name b"))
	require.NoError(t, dealRaid(tx, "b", boss.HP, rand.New(rand.NewPCG(1, 2)), t0))
	require.NoError(t, tx.Commit())
	a := vitalsAt(t, s, "a", t0)
	assert.False(t, a.out)
	assert.Equal(t, float64(a.max), a.hp)
	c := vitalsAt(t, s, "c", t0)
	assert.Equal(t, float64(c.max), c.hp, "the merely hurt are healed to full too")
}

func TestOnlyVariantsRage(t *testing.T) {
	for _, v := range []game.Variant{game.Normal, game.Void} {
		s := openTestStore(t)
		_, err := s.db.Exec(`UPDATE raids SET variant = ?`, v)
		require.NoError(t, err)
		for _, u := range []string{"a", "b", "c"} {
			require.NoError(t, s.TouchUser(u, "Name "+u))
			_, err := s.db.Exec(`INSERT INTO raid_dmg (raid, user, dmg) VALUES (0, ?, 100)`, u)
			require.NoError(t, err)
		}
		idx, _, boss, err := currentRaid(s.db)
		require.NoError(t, err)
		rng := rand.New(rand.NewPCG(7, 7))
		for i := 0; i < 1000; i++ {
			tx, err := s.db.Begin()
			require.NoError(t, err)
			require.NoError(t, bossAttack(tx, idx, boss, 5, rng, t0))
			_, err = tx.Exec(`UPDATE users SET hp = -1, out = 0`)
			require.NoError(t, err)
			require.NoError(t, tx.Commit())
		}
		var rages int
		require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = 'rage'`).Scan(&rages))
		if v == game.Normal {
			assert.Zero(t, rages)
			continue
		}
		assert.InDelta(t, 100, rages, 30, "about one threshold in ten")
		var text string
		require.NoError(t, s.db.QueryRow(`SELECT text FROM events WHERE kind = 'rage' LIMIT 1`).Scan(&text))
		assert.Regexp(t, `^💢 Void-.+ flies into a rage and goes for Name [abc]: \d+ damage\. Name [abc] is out of the raid\.$`, text)
	}
}

func TestVampiricWeaponsHeal(t *testing.T) {
	s := openTestStore(t)
	it := weapon(3, false)
	it.Weapon.Attr = game.AttrVampire
	id := give(t, s, "a", it)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	require.NoError(t, setHP(s.db, "a", 50, t0))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 100)}, ingest.Cursor{}))
	var rd int64
	require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits WHERE user = 'a'`).Scan(&rd))
	// 36% of max HP for each tenth (500) of the raid boss taken off.
	assert.InDelta(t, 50+36*float64(rd)/500, vitalsAt(t, s, "a", t0).hp, 0.01)
}

// TestKnockoutEndsArtefacts: a knocked-out player loses every artefact running.
func TestKnockoutEndsArtefacts(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	require.NoError(t, startEffect(s.db, "a", game.EffectLuck, t0))
	_, err := s.db.Exec(`UPDATE users SET boost = 4, boost_until = ? WHERE id = 'a'`, t0.Add(time.Hour).Unix())
	require.NoError(t, err)
	require.NoError(t, setHP(s.db, "a", 0, t0))
	me := mine(t, s, "a")
	assert.Equal(t, 1, me.Boost)
	assert.Empty(t, me.Effects)
}

// TestEarlyRaidsHitSofter: the first raid boss's sweeps are 30% of full
// size, growing 7% a raid kill (17 Dec 2026, the user).
func TestEarlyRaidsHitSofter(t *testing.T) {
	s := openTestStore(t)
	sweepKills = func(idx int) int { return idx }
	defer func() { sweepKills = func(int) int { return 10 } }()
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 199), hit(2, "b", 100)}, ingest.Cursor{}))
	_, dmg, _, err := currentRaid(s.db)
	require.NoError(t, err)
	if dmg >= 500 {
		t.Skip("crit rolled")
	}
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "c", 1+int(499-dmg))}, ingest.Cursor{}))
	es := eventsOf(t, s)
	require.Len(t, es, 1)
	assert.Contains(t, es[0].Text, "hits back at 90%: 8% of the HP of 3 players")
	assert.InDelta(t, 100-25*0.3, vitalsAt(t, s, "b", t0).hp, 0.01)
}

func TestSecondWindAndTaunt(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "secondwind"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50), hit(2, "b", 50)}, ingest.Cursor{}))
	require.NoError(t, setHP(s.db, "a", 5, t0))
	tx, _ := s.db.Begin()
	_, _, boss, _ := currentRaid(tx)
	require.NoError(t, bossAttack(tx, 0, boss, 1, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	a := vitalsAt(t, s, "a", t0)
	assert.False(t, a.out, "held on")
	assert.InDelta(t, 1, a.hp, 1e-9)
	assert.Equal(t, "spent", mine(t, s, "a").SecondWind)

	tx, _ = s.db.Begin()
	require.NoError(t, bossAttack(tx, 0, boss, 2, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	assert.True(t, vitalsAt(t, s, "a", t0).out, "spent: knocked out this time")

	// A Taunt draws every attack onto its holder.
	s = openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50), hit(2, "b", 50)}, ingest.Cursor{}))
	require.NoError(t, startEffect(s.db, "a", game.EffectTaunt, t0))
	tx, _ = s.db.Begin()
	require.NoError(t, bossAttack(tx, 0, boss, 1, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	assert.Less(t, vitalsAt(t, s, "a", t0).hp, 100.0)
	assert.InDelta(t, 100, vitalsAt(t, s, "b", t0).hp, 1e-9, "b is spared")
}

func TestSecondWindReadyAfterALadderKill(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "secondwind"))
	_, err := s.db.Exec(`UPDATE users SET second_wind = 1 WHERE id = 'a'`)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 290)}, ingest.Cursor{}))
	assert.Equal(t, "ready", mine(t, s, "a").SecondWind)
}

func TestThorns(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "thorns", "thorns"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	tx, _ := s.db.Begin()
	_, _, boss, _ := currentRaid(tx)
	require.NoError(t, bossAttack(tx, 0, boss, 1, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	n, err := s.ApplyPoison(t0)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	var raid, ladder int64
	var kind string
	require.NoError(t, s.db.QueryRow(`SELECT raid, ladder, kind FROM hits ORDER BY id DESC LIMIT 1`).Scan(&raid, &ladder, &kind))
	assert.Equal(t, "thorns", kind)
	assert.Equal(t, int64(2*game.ThornsChars), raid, "500 characters a Thorns at DPC 1")
	assert.Equal(t, raid, ladder, "and the same to your own boss")
}

// TestThornsThroughAShield: a Shield takes the sweep, Thorns still hit back.
func TestThornsThroughAShield(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "thorns"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	_, err := s.db.Exec(`UPDATE users SET adrenaline = 100 WHERE id = 'a'`)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("shield")), t0)
	require.NoError(t, err)
	tx, _ := s.db.Begin()
	_, _, boss, _ := currentRaid(tx)
	require.NoError(t, bossAttack(tx, 0, boss, 1, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	v := vitalsAt(t, s, "a", t0)
	assert.InDelta(t, float64(v.max), v.hp, 0.001, "the Shield took it")
	n, err := s.ApplyPoison(t0)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "Thorns hit back anyway")
}

// TestThornsSetOffNoAttack: Thorns damage crossing a tenth of the raid boss
// doesn't make it hit back again (17 Dec 2026: four Thorns chained).
func TestThornsSetOffNoAttack(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "thorns", "thorns", "thorns", "thorns"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	tx, _ := s.db.Begin()
	_, _, boss, _ := currentRaid(tx)
	require.NoError(t, bossAttack(tx, 0, boss, 1, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	before := len(eventsOf(t, s))
	_, err := s.ApplyPoison(t0)
	require.NoError(t, err)
	_, dmg, _, err := currentRaid(s.db)
	require.NoError(t, err)
	require.Greater(t, dmg, int64(game.RaidBaseHP/10), "the Thorns crossed at least one tenth")
	assert.Len(t, eventsOf(t, s), before, "and set off no attack")
}

// TestOneSweepAHit (S3): a hit that crosses three thresholds sets off one
// attack, at the deepest.
func TestOneSweepAHit(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 10), hit(2, "b", 10)}, ingest.Cursor{}))
	require.Empty(t, eventsOfKind(t, s, "attack"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "a", 1600)}, ingest.Cursor{})) // to ~32%: three thresholds
	es := eventsOfKind(t, s, "attack")
	require.Len(t, es, 1)
	assert.Contains(t, es[0].Text, "at 70%")
	assert.InDelta(t, 100-100*game.SweepShare(3, game.Normal, 10), vitalsAt(t, s, "b", t0).hp, 0.01)
}

// TestVampireHealsOnWhatLanded (B7): lifesteal counts only the damage that
// landed, not what was lost past a kill.
func TestVampireHealsOnWhatLanded(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "vampire", "vampire", "vampire", "vampire"))
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, "b", "Name b"))
	// Leave a twentieth of the boss: half a tenth.
	require.NoError(t, dealRaid(tx, "b", boss.HP-boss.HP/20, rand.New(rand.NewPCG(1, 2)), t0))
	require.NoError(t, tx.Commit())
	require.NoError(t, setHP(s.db, "a", 1, t0))
	// A hit worth the whole boss: it kills, and everyone is healed to full
	// anyway, so check the heal itself first.
	v, err := loadVitals(s.db, "a", t0)
	require.NoError(t, err)
	lo := game.LoadoutOf(weapon(0, true, "vampire", "vampire", "vampire", "vampire").Weapon)
	assert.InDelta(t, game.Heal(boss.HP/20, boss.HP, v.max, lo), float64(v.max)*0.8*0.5, 1e-9)
	tx, err = s.db.Begin()
	require.NoError(t, err)
	landed, err := dealRaidAs(tx, "a", boss.HP, true, rand.New(rand.NewPCG(1, 3)), t0)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	assert.Equal(t, boss.HP/20, landed, "what a killing hit landed")
}

// TestTauntHalvesAttacks (R12): attacks land on the Taunt's holder alone, at
// half strength.
func TestTauntHalvesAttacks(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50), hit(2, "b", 50)}, ingest.Cursor{}))
	require.NoError(t, startEffect(s.db, "a", game.EffectTaunt, t0))
	tx, err := s.db.Begin()
	require.NoError(t, err)
	_, _, boss, err := currentRaid(tx)
	require.NoError(t, err)
	require.NoError(t, bossAttack(tx, 0, boss, 1, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	a := vitalsAt(t, s, "a", t0)
	full := game.SweepShare(1, boss.Variant, sweepKills(0))
	assert.InDelta(t, float64(a.max)*(1-full*game.TauntShare), a.hp, 1e-9, "half the attack")
	assert.InDelta(t, 100, vitalsAt(t, s, "b", t0).hp, 1e-9, "b is spared")
}

func TestKnockoutUsesHerVerbAndTaunt(t *testing.T) {
	s3Roster(t, `{"id":"yuki","name":"Yuki","lines":["Chill."],"verbs":["freezes %s solid"]}`)
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50), hit(2, "b", 50)}, ingest.Cursor{}))
	require.NoError(t, setHP(s.db, "a", 10, t0))
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "b", 400)}, ingest.Cursor{}))
	es := eventsOf(t, s)
	require.Len(t, es, 2)
	assert.Equal(t, `Yuki hits back at 90%: 25% of the HP of 2 players. "Chill."`, es[0].Text)
	assert.Equal(t, `☠️ Yuki freezes Name a solid. "Chill."`, es[1].Text)
}

// TestRaidLevelAttacks: a raid boss with a level hits for the same hit points
// whoever it hits, but less off someone far below it.
func TestRaidLevelAttacks(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50), hit(2, "b", 50), hit(3, "c", 50)}, ingest.Cursor{}))
	for u, level := range map[string]int{"a": 93, "b": 76, "c": 17} {
		_, err := s.db.Exec(`UPDATE users SET xp = ?, hp = ? WHERE id = ?`, game.LevelXP(level), game.MaxHP(level), u)
		require.NoError(t, err)
	}
	_, err := s.db.Exec(`UPDATE raids SET level = 76`)
	require.NoError(t, err)

	st, err := s.State("c", t0)
	require.NoError(t, err)
	assert.Equal(t, 76, st.Threat.Level)
	assert.InDelta(t, 850*0.25, st.Threat.HP, 1)
	assert.InDelta(t, 260*0.25*game.AttackCap, st.Threat.Yours, 1)

	tx, err := s.db.Begin()
	require.NoError(t, err)
	idx, _, boss, err := currentRaid(tx)
	require.NoError(t, err)
	require.NoError(t, bossAttack(tx, idx, boss, 1, nil, t0))
	require.NoError(t, tx.Commit())
	assert.InDelta(t, 1020-212.5, vitalsAt(t, s, "a", t0).hp, 0.01)
	assert.InDelta(t, 850-212.5, vitalsAt(t, s, "b", t0).hp, 0.01)
	assert.InDelta(t, 260-81.25, vitalsAt(t, s, "c", t0).hp, 0.01)
	es := eventsOf(t, s)
	assert.Contains(t, es[0].Text, "hits back at 90%: 213 damage to 3 players.")
	assert.Equal(t, "90%: 213 HP off 3 players", es[0].Short)
}

// TestNextRaidBossLevel: the next raid boss takes its level from who fought
// the last one.
func TestNextRaidBossLevel(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	_, err := s.db.Exec(`UPDATE users SET xp = ?`, game.LevelXP(50))
	require.NoError(t, err)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	idx, _, boss, err := currentRaid(tx)
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE raid_dmg SET dmg = ? WHERE raid = ?`, boss.HP, idx)
	require.NoError(t, err)
	_, err = killRaid(tx, idx, boss, "Name a", rand.New(rand.NewPCG(7, 7)), t0)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	level, err := raidLevel(s.db, idx+1)
	require.NoError(t, err)
	assert.Greater(t, level, 50, "with the XP from the kill")
	assert.Equal(t, vitalsAt(t, s, "a", t0).level, level)
}
