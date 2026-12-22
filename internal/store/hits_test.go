package store

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEffectsInMessages: Lucky Charm, Venom, Vorpal Edge, Midas and Echo
// change what messages do, and show on the You panel.
func TestEffectsInMessages(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	// The Shield keeps the raid boss's attacks off: a knockout would end them all.
	for _, e := range []game.Effect{game.EffectMidas, game.EffectEcho, game.EffectVorpal, game.EffectShield} {
		require.NoError(t, startEffect(s.db, "a", e, t0))
	}
	var hits []ingest.Hit
	for i := 1; i <= 400; i++ {
		hits = append(hits, hit(uint64(i), "a", 25))
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
	me := mine(t, s, "a")
	assert.Equal(t, int64(10000), me.Slopcoin, "25 slopcoin a 25-character message (R12)")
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
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	assert.Equal(t, int64(10000), mine(t, s, "a").Slopcoin)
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
	var hits []ingest.Hit
	for i := 1; i <= 200; i++ {
		hits = append(hits, hit(uint64(i), "a", 25))
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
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

func TestAftershock(t *testing.T) {
	raidOf := func(uniques ...string) int64 {
		s := openTestStore(t)
		wearNew(t, s, "a", withUniques(weapon(0, true), uniques...))
		require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 290)}, ingest.Cursor{}))
		require.NoError(t, s.Apply([]ingest.Hit{hit(2, "a", 20)}, ingest.Cursor{})) // boss 1 (150 HP at most x3) is dead by now
		var raid int64
		require.NoError(t, s.db.QueryRow(`SELECT raid FROM hits WHERE user = 'a' ORDER BY id LIMIT 1`).Scan(&raid))
		return raid
	}
	assert.Equal(t, 2*raidOf(), raidOf("aftershock"), "the killing message hits the raid boss twice")
}

func TestOpener(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "opener"))
	h1, h2, h3 := hit(1, "a", 20), hit(2, "a", 20), hit(3, "a", 20)
	h2.At = t0.Add(time.Minute)
	h3.At = t0.Add(12 * time.Minute)
	for _, h := range []ingest.Hit{h1, h2, h3} {
		require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))
	}
	rows, err := s.db.Query(`SELECT raid, special FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id`)
	require.NoError(t, err)
	defer rows.Close()
	var raids []int64
	var specials []string
	for rows.Next() {
		var r int64
		var sp string
		require.NoError(t, rows.Scan(&r, &sp))
		raids, specials = append(raids, r), append(specials, sp)
	}
	require.Len(t, raids, 3)
	assert.Equal(t, 3*raids[1], raids[0])
	assert.Equal(t, 3*raids[1], raids[2], "ten minutes quiet: an opener again")
	assert.Contains(t, specials[0], "opener")
	assert.NotContains(t, specials[1], "opener")
}

func TestMegaLuckyFindsComeInPairs(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "lucky", "lucky", "lucky", "superlucky", "megalucky"))
	var hits []ingest.Hit
	for i := 1; i <= 150; i++ { // hits keep the newest 200
		hits = append(hits, hit(uint64(i), "a", 5))
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
	var finds, msgs int
	require.NoError(t, s.db.QueryRow(`SELECT count(*), count(DISTINCT at || found) FROM hits WHERE user = 'a' AND found != ''`).Scan(&msgs, &finds))
	var items int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM items WHERE user = 'a' AND source = 'a lucky find'`).Scan(&items))
	require.Positive(t, msgs)
	assert.Equal(t, 2*msgs, items)
}

// TestMutators (M3): each bends the raid fight's rules, and only the raid's.
func TestMutators(t *testing.T) {
	t.Run("instagib", func(t *testing.T) {
		s := openTestStore(t)
		wearNew(t, s, "a", weapon(0, true, "poison5"))
		setMutator(t, s, game.Instagib)
		for i := range 5 {
			require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(10+i), "a", 100)}, ingest.Cursor{}))
			rd, _, crit := lastHit(t, s, "a")
			assert.True(t, crit)
			assert.Equal(t, int64(200), rd, "every message crits")
		}
		var pr, pl int64
		require.NoError(t, s.db.QueryRow(`SELECT SUM(raid), SUM(ladder) FROM poison`).Scan(&pr, &pl))
		assert.Zero(t, pr, "no poison on the raid boss")
		assert.Positive(t, pl, "your own boss still takes it")
	})
	t.Run("arena", func(t *testing.T) {
		s := openTestStore(t)
		w := weapon(1, true, "damage", "damage", "damage", "damage", "damage", "damage")
		w.Weapon.Identified = true
		wearNew(t, s, "a", w)
		setMutator(t, s, game.Arena)
		require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 100)}, ingest.Cursor{}))
		rd, ld, crit := lastHit(t, s, "a")
		require.False(t, crit)
		assert.Equal(t, int64(120), rd, "the level's +20% only")
		assert.Equal(t, int64(192), ld, "power-ups still count on your own boss (x1.2 x1.6)")
	})
	t.Run("berserk", func(t *testing.T) {
		s := openTestStore(t)
		setMutator(t, s, game.Berserk)
		require.NoError(t, s.Apply([]ingest.Hit{hit(1, "b", 10), hit(2, "a", 100)}, ingest.Cursor{}))
		rd, ld, _ := lastHit(t, s, "a")
		assert.Equal(t, int64(150+15), rd, "+50%, then b's rally")
		assert.Equal(t, int64(100), ld)
		require.NoError(t, s.Apply([]ingest.Hit{hit(3, "a", 400)}, ingest.Cursor{})) // past 90%
		assert.InDelta(t, 100-150*game.SweepShare(1, game.Normal, 10), vitalsAt(t, s, "b", t0).hp, 0.01, "attacks take half as much again")
	})
	t.Run("last man standing", func(t *testing.T) {
		s := openTestStore(t)
		require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 10), hit(2, "b", 10)}, ingest.Cursor{}))
		setMutator(t, s, game.LastMan)
		require.NoError(t, setHP(s.db, "b", 0, t0))
		give(t, s, "a", thing("medkit"))
		_, err := s.Revive("a", "b", t0)
		refused(t, err, "Last Man Standing")
		me := mine(t, s, "a")
		for _, it := range me.Items {
			if it.Thing == "medkit" {
				assert.Equal(t, "Last Man Standing: no Medkits", it.Why)
			}
		}
		require.NoError(t, s.Apply([]ingest.Hit{hit(3, "a", game.RaidBaseHP)}, ingest.Cursor{}))
		ks, err := s.kills(`WHERE k.kind = 'raid'`)
		require.NoError(t, err)
		var standing []string
		for _, a := range ks[0].Awards {
			if a.Award == AwardLastMan {
				standing = append(standing, a.Name)
			}
		}
		assert.Equal(t, []string{"Name a"}, standing, "b was knocked out")
	})
	t.Run("sudden death", func(t *testing.T) {
		s := openTestStore(t)
		setMutator(t, s, game.SuddenDeath)
		st, err := s.State("", t0)
		require.NoError(t, err)
		assert.Equal(t, int64(game.RaidBaseHP*3/2), st.Raid.HP)
		assert.Equal(t, "Sudden Death", st.Raid.MutatorName)
		assert.Equal(t, t0.Unix()+game.SuddenDeathTire, st.Threat.TireFrom)
		st, err = s.State("", t0.Add(3*time.Hour))
		require.NoError(t, err)
		assert.Equal(t, int64(game.RaidBaseHP*3/2/2), st.Raid.HP, "half tired by 3 hours")
	})
}

// TestMinimumHit (R5): a person's message does at least 1/2,000,000 of the raid
// boss's full hit points a character, however weak their gun; a bot's
// doesn't, and a strong gun is unchanged.
func TestMinimumHit(t *testing.T) {
	s := openTestStore(t)
	_, err := s.db.Exec(`UPDATE raids SET power = 100000 WHERE idx = 0`) // 500 million HP
	require.NoError(t, err)
	_, _, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	assert.Equal(t, int64(7500), game.MinRaidHit(boss.HP, 30))
	bot := hit(2, "bot", 30)
	bot.Bot = true
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 30)}, ingest.Cursor{}))
	assert.Equal(t, int64(7500), raidDealt(t, s, 0, "a"), "0.0015% of the boss")
	require.NoError(t, s.Apply([]ingest.Hit{bot}, ingest.Cursor{}))
	assert.Less(t, raidDealt(t, s, 0, "bot"), int64(7500), "bots hit as their guns do")
	assert.Less(t, ladderDealt(t, s, "a"), int64(7500), "your own boss takes your gun's damage")
	var uncounted int64
	require.NoError(t, s.db.QueryRow(`SELECT slices FROM raids WHERE idx = 0`).Scan(&uncounted))
	assert.InDelta(t, 7500-ladderDealt(t, s, "a"), uncounted, 60, "the minimum doesn't size the next boss, the gun does")
}

// TestRaidResize (22 Dec 2026): the boss that's up keeps the old minimum, the
// next one gets the size that was waiting, once.
func TestRaidResize(t *testing.T) {
	s := openTestStore(t)
	_, err := s.db.Exec(`UPDATE raids SET power = 1000 WHERE idx = 0`) // 5 million HP
	require.NoError(t, err)
	require.NoError(t, setMeta(s.db, raidResizeKey, "50"))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 30)}, ingest.Cursor{}))
	assert.Equal(t, int64(7500), raidDealt(t, s, 0, "a"), "the old minimum")
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, dealRaid(tx, "a", 5_000_000, rand.New(rand.NewPCG(1, 1)), t0))
	require.NoError(t, tx.Commit())
	var power float64
	require.NoError(t, s.db.QueryRow(`SELECT power FROM raids WHERE idx = 1`).Scan(&power))
	assert.Equal(t, 50.0, power)
	on, err := raidResizing(s.db)
	require.NoError(t, err)
	assert.False(t, on)
}

// TestMidasCharmPaysACharacter (R12): the Midas Charm pays a slopcoin for
// every character.
func TestMidasCharmPaysACharacter(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	require.NoError(t, startEffect(s.db, "a", game.EffectMidas, t0))
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 57)}, ingest.Cursor{}))
	assert.Equal(t, int64(57), coins(t, s, "a"))
}

func TestApplyDamagesRaidAndLadder(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 100), hit(2, "b", 50)}, ingest.Cursor{Offset: 10, LastID: 2}))

	st, err := s.State("a", t0)
	require.NoError(t, err)
	// Raid boss 1 has no weakness to these; crits may double a hit.
	assert.GreaterOrEqual(t, st.Raid.Dmg, int64(150))
	assert.Equal(t, "Raid boss 1", st.Raid.Name)
	require.Len(t, st.RaidTop, 2)
	assert.Equal(t, "Name a", st.RaidTop[0].Name)
	require.NotNil(t, st.Me)
	assert.Equal(t, "Boss 1", st.Me.Boss.Name)
	assert.GreaterOrEqual(t, st.Me.Boss.Dmg, int64(100))
	assert.Equal(t, int64(1), st.Me.Messages)
	require.Len(t, st.Hits, 2)
	assert.Equal(t, "b", st.Hits[0].User, "newest first")

	cur, ok, err := s.Cursor()
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, ingest.Cursor{Offset: 10, LastID: 2}, cur)
}

func TestApplyIsDeterministic(t *testing.T) {
	run := func() *State {
		s := openTestStore(t)
		for i := 1; i <= 40; i++ {
			require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(i), "a", 150)}, ingest.Cursor{}))
		}
		st, err := s.State("a", t0)
		require.NoError(t, err)
		return st
	}
	a, b := run(), run()
	assert.Equal(t, a.Me, b.Me)
	assert.Equal(t, a.Raid, b.Raid)
}

func TestWeaponChangesDamage(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(10, false))
	msg, err := s.Use("a", id, t0)
	require.NoError(t, err)
	assert.Equal(t, "The Heroic Minigun is a Minigun +10.", msg, "wearing identifies it")
	_, err = s.Use("b", id, t0)
	assert.ErrorIs(t, err, ErrNotYours)

	// Message 3's crit roll doesn't crit (checked), so 100 chars at +200% is 300.
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "a", 100)}, ingest.Cursor{}))
	st, err := s.State("a", t0)
	require.NoError(t, err)
	require.False(t, st.Hits[0].Crit)
	assert.Equal(t, int64(300), st.Hits[0].Raid)
	me := find(st.Me, id)
	assert.True(t, me.Equipped)
	assert.Equal(t, "Unequip", me.Action)

	// The side bar shows it.
	require.Len(t, st.Players, 1)
	require.NotNil(t, st.Players[0].Weapon)
	assert.Equal(t, "Minigun +10", st.Players[0].Weapon.Name)
	assert.Equal(t, int64(300), st.Players[0].Dealt)

	_, err = s.Unequip("a", "weapon", t0)
	require.NoError(t, err)
	assert.False(t, find(mine(t, s, "a"), id).Equipped)
}

func TestLuckyFinds(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "superlucky", "lucky", "lucky", "lucky"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var hits []ingest.Hit
	for i := 1; i <= 400; i++ {
		hits = append(hits, hit(uint64(100+i), "a", 5))
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
	its, err := items(s.db, "a", `AND source = 'a lucky find'`)
	require.NoError(t, err)
	// 6% a message: about 24 of 400.
	assert.InDelta(t, 24, len(its), 14)
}

func TestUniqueEffects(t *testing.T) {
	s := openTestStore(t)
	w := weapon(5, true)
	w.Rarity = game.Ultimate
	w.Weapon.Uniques = []string{"doubletap", "thunder"}
	id := give(t, s, "a", w)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var hits []ingest.Hit
	for i := 1; i <= keepHits; i++ { // the hits table keeps the newest keepHits
		hits = append(hits, hit(uint64(i), "a", 1))
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
	var doubles, thunders int
	rows, err := s.db.Query(`SELECT special FROM hits`)
	require.NoError(t, err)
	for rows.Next() {
		var sp string
		require.NoError(t, rows.Scan(&sp))
		doubles += strings.Count(sp, "double")
		thunders += strings.Count(sp, "thunder")
	}
	rows.Close()
	assert.InDelta(t, 20, doubles, 11, "10% double taps")
	assert.InDelta(t, 10, thunders, 8, "5% thunderclaps")
	st, err := s.State("a", t0)
	require.NoError(t, err)
	var shown bool
	for _, h := range st.Hits {
		shown = shown || len(h.Special) > 0
	}
	assert.True(t, shown, "the page sees them")
}

func TestMidasAndPlunder(t *testing.T) {
	run := func(uniques ...string) (*Store, int64, []KillView) {
		s := openTestStore(t)
		w := weapon(5, true)
		w.Weapon.Uniques = uniques
		id := give(t, s, "a", w)
		_, err := s.Use("a", id, t0)
		require.NoError(t, err)
		require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 290), hit(3, "a", 290)}, ingest.Cursor{}))
		ks, err := s.kills(`WHERE k.kind = 'ladder'`)
		require.NoError(t, err)
		require.NotEmpty(t, ks)
		return s, mine(t, s, "a").Slopcoin, ks
	}
	_, coins, _ := run()
	assert.Zero(t, coins)

	_, coins, ks := run("midas")
	var want int64
	for _, k := range ks {
		want += int64(10 * (k.BossIdx + 1))
	}
	assert.Equal(t, want, coins, "Midas: 10 x each boss's number")

	_, _, ks = run("plunder")
	for _, k := range ks {
		assert.GreaterOrEqual(t, len(k.Drops), 2, "Plunder: the weapon and an extra, at least (%s)", k.Boss)
	}
}

func TestVoiceIsPlainDamage(t *testing.T) {
	s := openTestStore(t)
	// A level 9 player with a +1 weapon with every effect a message could roll.
	_, err := s.db.Exec(`INSERT INTO users (id, name, xp) VALUES ('a', 'a', ?)`, game.LevelXP(9))
	require.NoError(t, err)
	w := game.Item{Kind: game.KindWeapon, Rarity: game.Ultimate, Weapon: &game.Weapon{Gun: "Railgun", Level: 1,
		Power: true, Slots: 6, PowerUps: []string{"vorpal", "poison5", "superlucky"},
		Uniques: []string{"doubletap", "thunder", "executioner"}}}
	id := give(t, s, "a", w)
	_, err = s.Use("a", id, t0)
	require.NoError(t, err)

	var hits []ingest.Hit
	for i := range 5 { // five minutes: not enough for the raid boss to hit back
		h := hit(uint64(1000+i), "a", ingest.VoiceChars(60))
		h.Voice = true
		h.At = t0.Add(time.Duration(i) * time.Minute)
		hits = append(hits, h)
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))

	st, err := s.State("a", t0.Add(5*time.Minute))
	require.NoError(t, err)
	per := int64(math.Round(float64(ingest.VoiceChars(60)) * 1.2 * game.LevelMult(9)))
	assert.Equal(t, 5*per, st.Raid.Dmg, "no crits, procs or poison")
	assert.Equal(t, 5*per, st.Me.Dealt)
	assert.Zero(t, st.Me.Messages, "voice isn't messages")
	assert.InDelta(t, 100, st.Me.Adrenaline, 1e-9, "the bar, all free")
	for _, it := range st.Me.Items {
		assert.NotEqual(t, "a lucky find", it.Source)
	}
	var poison int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM poison`).Scan(&poison))
	assert.Zero(t, poison)
	assert.Equal(t, "voice", st.Hits[0].Kind)
}

// TestEnergyFindsArtefacts: Energy is Lucky for artefacts. Five Energy
// power-ups and an Energy weapon at +10 are 10% a message.
func TestEnergyFindsArtefacts(t *testing.T) {
	s := openTestStore(t)
	w := weapon(10, true, "energy", "energy", "energy", "energy", "energy")
	w.Weapon.Attr = game.AttrEnergy
	id := give(t, s, "a", w)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)

	var hits []ingest.Hit
	for i := range 1000 {
		h := hit(uint64(5000+i), "a", 5)
		h.At = t0.Add(time.Duration(i) * time.Second)
		hits = append(hits, h)
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))

	var n, other int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE user = 'a' AND source = 'a surge of energy' AND kind = 'artefact'`).Scan(&n))
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE user = 'a' AND source = 'a surge of energy' AND kind != 'artefact'`).Scan(&other))
	assert.InDelta(t, 100, n, 35, "about 1 message in 10")
	assert.Zero(t, other, "only artefacts")
	assert.InDelta(t, 10, game.LoadoutOf(w.Weapon).ArtefactPct, 1e-9)
}

// TestBossTraits: a boss weak to poison takes double poison, one resisting
// it half; new bosses roll their own traits.
func TestBossTraits(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "poisonp")) // 100% of each hit as poison
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	poisonFor := func(traits game.Traits, msg uint64) int64 {
		_, err := s.db.Exec(`UPDATE raids SET traits = ? WHERE ended IS NULL`, traits.Encode())
		require.NoError(t, err)
		_, err = s.db.Exec(`UPDATE users SET ladder_traits = ? WHERE id = 'a'`, game.Traits{}.Encode())
		require.NoError(t, err)
		_, err = s.db.Exec(`DELETE FROM poison`)
		require.NoError(t, err)
		require.NoError(t, s.Apply([]ingest.Hit{hit(msg, "a", 30)}, ingest.Cursor{}))
		var p int64
		require.NoError(t, s.db.QueryRow(`SELECT COALESCE(SUM(raid), 0) FROM poison`).Scan(&p))
		return p
	}
	plain := poisonFor(game.Traits{}, 3)
	require.Positive(t, plain)
	assert.InDelta(t, plain*2, poisonFor(game.Traits{Weak: []game.Trait{game.TraitPoison}}, 4), 2)
	assert.InDelta(t, plain/2, poisonFor(game.Traits{Resist: []game.Trait{game.TraitPoison}}, 5), 2)

	st, err := s.State("a", t0)
	require.NoError(t, err)
	assert.Equal(t, "Resists poison", st.Raid.ResistText)

	// New ladder bosses roll their own.
	rollTraits = func(r game.RNG) game.Traits { return game.RollTraits(r) }
	defer func() { rollTraits = func(game.RNG) game.Traits { return game.Traits{} } }()
	require.NoError(t, s.Apply([]ingest.Hit{hit(6, "a", 300)}, ingest.Cursor{}))
	var traits string
	require.NoError(t, s.db.QueryRow(`SELECT ladder_traits FROM users WHERE id = 'a'`).Scan(&traits))
	assert.Contains(t, traits, "|", "rolled")
}
