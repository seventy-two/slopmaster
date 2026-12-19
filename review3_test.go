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

// Review 3 (16 Dec 2026): the user's picks.

func wearNew(t *testing.T, s *Store, user string, it game.Item) int64 {
	t.Helper()
	id := give(t, s, user, it)
	_, err := s.Use(user, id, t0)
	require.NoError(t, err)
	return id
}

func withUniques(it game.Item, u ...string) game.Item {
	it.Weapon.Uniques = u
	return it
}

// killRaidNow has b deal the raid boss's HP in one go.
func killRaidNow(t *testing.T, s *Store, user string) {
	t.Helper()
	_, dmg, boss, err := currentRaid(s.db)
	require.NoError(t, err)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	require.NoError(t, touchUser(tx, user, "Name "+user))
	require.NoError(t, dealRaid(tx, user, boss.HP-dmg, rand.New(rand.NewPCG(1, 2)), t0))
	require.NoError(t, tx.Commit())
}

func TestWelcomePackForNewcomers(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 5), hit(2, "a", 5)}, Cursor{}))
	var packs int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM items WHERE user = 'a' AND data LIKE '%"welcome"%'`).Scan(&packs))
	assert.Equal(t, 1, packs, "on the first message only")
}

func TestFinisher(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
	killRaidNow(t, s, "b")
	ks, err := s.Announcements(0)
	require.NoError(t, err)
	require.Len(t, ks, 1)
	assert.Equal(t, "Name b", ks[0].Finisher)

	// A bot (or someone on autopilot) gets the extra but isn't named.
	_, err = s.db.Exec(`UPDATE users SET bot = 1 WHERE id = 'c'`)
	require.NoError(t, err)
	require.NoError(t, s.TouchUser("c", "Name c"))
	_, err = s.db.Exec(`UPDATE users SET bot = 1 WHERE id = 'c'`)
	require.NoError(t, err)
	killRaidNow(t, s, "c")
	ks, err = s.Announcements(ks[0].ID)
	require.NoError(t, err)
	require.Len(t, ks, 1)
	assert.Empty(t, ks[0].Finisher)
}

func TestFinisherGetsOneMoreExtra(t *testing.T) {
	// The same kill with and without the finisher's hit: one more item.
	count := func(finisher string) int {
		s := openTestStore(t)
		require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
		_, _, boss, _ := currentRaid(s.db)
		tx, _ := s.db.Begin()
		require.NoError(t, touchUser(tx, "b", "Name b"))
		require.NoError(t, touchUser(tx, "z", "Name z"))
		_, err := tx.Exec(`INSERT INTO raid_dmg (raid, user, dmg) VALUES (0, 'b', ?)`, boss.HP-50)
		require.NoError(t, err)
		_, err = killRaid(tx, 0, boss, finisher, rand.New(rand.NewPCG(7, 7)), t0)
		require.NoError(t, err)
		var n int
		require.NoError(t, tx.QueryRow(`SELECT count(*) FROM items WHERE user = 'b'`).Scan(&n))
		require.NoError(t, tx.Commit())
		return n
	}
	assert.Equal(t, count("z")+1, count("b"))
}

func TestAftershock(t *testing.T) {
	raidOf := func(uniques ...string) int64 {
		s := openTestStore(t)
		wearNew(t, s, "a", withUniques(weapon(0, true), uniques...))
		require.NoError(t, s.Apply([]Hit{hit(1, "a", 290)}, Cursor{}))
		require.NoError(t, s.Apply([]Hit{hit(2, "a", 20)}, Cursor{})) // boss 1 (150 HP at most x3) is dead by now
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
	for _, h := range []Hit{h1, h2, h3} {
		require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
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

func TestSecondWindAndTaunt(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "secondwind"))
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50), hit(2, "b", 50)}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50), hit(2, "b", 50)}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 290)}, Cursor{}))
	assert.Equal(t, "ready", mine(t, s, "a").SecondWind)
}

func TestThorns(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "thorns", "thorns"))
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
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

func TestQuietPlayersArentPosted(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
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

func TestReviveAFriend(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50), hit(2, "b", 50)}, Cursor{}))
	require.NoError(t, setHP(s.db, "a", 0, t0))
	_, err := s.Revive("b", "a", t0)
	assert.ErrorContains(t, err, "no Medkit")
	give(t, s, "b", thing("medkit"))
	assert.Equal(t, 1, mine(t, s, "b").Medkits)
	msg, err := s.Revive("b", "a", t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "Name a")
	assert.False(t, vitalsAt(t, s, "a", t0).out)
	assert.Zero(t, mine(t, s, "b").Medkits)
	_, err = s.Revive("b", "a", t0)
	assert.Error(t, err)
	news, err := s.News(0)
	require.NoError(t, err)
	assert.Equal(t, "🩹 Name b gets Name a back on their feet.", news[len(news)-1].Text)
}

func TestArtefactsAddUp(t *testing.T) {
	s := openTestStore(t)
	w := weapon(2, true, "energy", "energy", "energy", "energy", "energy")
	w.Weapon.Attr = game.AttrEnergy // a bar of 220: two Shields and two Double Damages
	wearNew(t, s, "a", w)
	var hits []Hit
	for i := 1; i < 40; i++ {
		hits = append(hits, hit(uint64(i), "a", 290))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	for range 2 {
		_, err := s.Use("a", give(t, s, "a", thing("shield")), t0)
		require.NoError(t, err)
	}
	fx, err := effects(s.db, "a", t0)
	require.NoError(t, err)
	assert.Equal(t, t0.Unix()+game.EffectMaxSeconds, fx[game.EffectShield], "two hours at most")

	var more []Hit
	for i := 100; i < 140; i++ {
		more = append(more, hit(uint64(i), "a", 290))
	}
	require.NoError(t, s.Apply(more, Cursor{}))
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
	require.NoError(t, s2.Apply([]Hit{hit(1, "b", 290), hit(2, "b", 290), hit(3, "b", 290), hit(4, "b", 290), hit(5, "b", 290), hit(6, "b", 290)}, Cursor{}))
	_, err = s2.Use("b", give(t, s2, "b", thing("hourglass")), t0)
	assert.ErrorContains(t, err, "no artefacts running")
}

func TestExtractor(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "damage", "poison"))
	ex := give(t, s, "a", thing("extractor"))
	assert.Empty(t, find(mine(t, s, "a"), ex).Why)
	msg, err := s.Extract("a", ex, 1, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "Poison")
	me := mine(t, s, "a")
	var worn ItemView
	var poison bool
	for _, it := range me.Items {
		if it.Equipped {
			worn = it
		}
		poison = poison || it.Thing == "poison"
	}
	assert.Len(t, worn.PowerUps, 1)
	assert.True(t, poison, "back in the bag")
	assert.Len(t, me.Items, 2, "the Extractor is used up")
}

func TestTryOnAndSellUnknown(t *testing.T) {
	s := openTestStore(t)
	good := wearNew(t, s, "a", weapon(5, true, "damage5"))
	worse := give(t, s, "a", weapon(1, false))
	msg, err := s.TryOn("a", worse, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "back in the bag")
	assert.True(t, find(mine(t, s, "a"), good).Equipped)
	assert.Positive(t, find(mine(t, s, "a"), worse).DPC, "identified")

	better := weapon(5, true, "damage5", "damage5", "damage")
	better.Weapon.Slots = 20
	bid := give(t, s, "a", better)
	cursed := give(t, s, "a", weapon(-2, false))
	msg, err = s.TryOn("a", 0, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "keep it on")
	assert.Contains(t, msg, "cursed")
	assert.True(t, find(mine(t, s, "a"), cursed).Equipped, "the curse sticks")
	assert.False(t, find(mine(t, s, "a"), bid).Equipped)

	// Selling weapons with no power-ups in bulk, up to a rarity, identified
	// or not (18 Dec 2026, the user).
	s = openTestStore(t)
	junk := weapon(0, false)
	junk.Rarity = game.Junk
	common := weapon(0, false)
	common.Rarity = game.Common
	give(t, s, "b", junk)
	give(t, s, "b", common)
	give(t, s, "b", weapon(0, false)) // Heroic: rarer than asked
	known := weapon(0, false)
	known.Weapon.Identified = true
	known.Rarity = game.Junk
	give(t, s, "b", known)
	setCoins(t, s, "b", 0)
	msg, err = s.SellUnknown("b", game.Common)
	require.NoError(t, err)
	assert.Equal(t, "Sold 3 weapons for 9 slopcoin (9 in all).", msg, "unidentified a quarter off, at least 1 each")
	assert.Len(t, mine(t, s, "b").Items, 1, "only the Heroic is left")
}

func TestBotsRelistCheaperAndQuietly(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "bot", thing("megacrit"))
	_, err := s.db.Exec(`UPDATE users SET bot = 1 WHERE id = 'bot'`)
	require.NoError(t, err)
	_, err = s.List("bot", id, 400, 1, t0)
	require.NoError(t, err)
	news, err := s.News(0)
	require.NoError(t, err)
	assert.Empty(t, news, "bots' listings aren't posted")
	_, err = s.SettleExchange(t0.Add(2 * time.Hour))
	require.NoError(t, err)
	var back ItemView
	for _, it := range mine(t, s, "bot").Items {
		back = it
	}
	assert.Equal(t, 1, back.Relists)
}

func TestAutopilotOnlyWears(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 5)}, Cursor{}))
	mythic := weapon(6, true)
	mythic.Rarity = game.Mythic
	mid := give(t, s, "a", mythic)
	give(t, s, "a", weapon(3, false)) // unidentified Heroic: could be cursed
	give(t, s, "a", thing("damage"))
	_, err := s.RunBots(t0)
	require.NoError(t, err)
	me := mine(t, s, "a")
	assert.True(t, find(me, mid).Equipped)
	for _, it := range me.Items {
		if it.Kind == game.KindPowerUp || it.Kind == game.KindChest {
			assert.False(t, it.Equipped)
		}
		if it.Rarity == game.Heroic && it.Kind == game.KindWeapon {
			assert.Zero(t, it.DPC, "never risks a curse")
		}
	}
	assert.Len(t, me.Items, 4, "nothing opened, sold or slotted")

	// Once they've opened the page it stops.
	_, err = s.db.Exec(`UPDATE users SET joined = 1 WHERE id = 'a'`)
	require.NoError(t, err)
	_, err = s.Unequip("a", "weapon", t0)
	require.NoError(t, err)
	_, err = s.RunBots(t0)
	require.NoError(t, err)
	assert.False(t, find(mine(t, s, "a"), mid).Equipped)
}

func TestDailyDeal(t *testing.T) {
	s := openTestStore(t)
	thingID, price := game.DailyDeal(dealDay(t0))
	require.NotEmpty(t, thingID)
	assert.Equal(t, game.DealMult*game.ThingCoins(thingID), price)
	require.NoError(t, s.TouchUser("a", "Name a"))
	setCoins(t, s, "a", 2*price)
	_, err := s.Buy("a", thingID, t0)
	require.NoError(t, err)
	assert.True(t, mine(t, s, "a").DealBought)
	_, err = s.Buy("a", thingID, t0)
	assert.ErrorContains(t, err, "today's deal")
	// A new day, a new deal (maybe the same thing).
	d2, _ := game.DailyDeal(dealDay(t0.Add(24 * time.Hour)))
	_, err = s.Buy("a", d2, t0.Add(24*time.Hour))
	if err != nil {
		assert.True(t, strings.Contains(err.Error(), "slopcoin"), err.Error())
	}
}

func TestMegaLuckyFindsComeInPairs(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "lucky", "lucky", "lucky", "superlucky", "megalucky"))
	var hits []Hit
	for i := 1; i <= 150; i++ { // hits keep the newest 200
		hits = append(hits, hit(uint64(i), "a", 5))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	var finds, msgs int
	require.NoError(t, s.db.QueryRow(`SELECT count(*), count(DISTINCT at || found) FROM hits WHERE user = 'a' AND found != ''`).Scan(&msgs, &finds))
	var items int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM items WHERE user = 'a' AND source = 'a lucky find'`).Scan(&items))
	require.Positive(t, msgs)
	assert.Equal(t, 2*msgs, items)
}

// TestThornsThroughAShield: a Shield takes the sweep, Thorns still hit back.
func TestThornsThroughAShield(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "thorns"))
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 50)}, Cursor{}))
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

// TestSellBare: Sell all sells every bag weapon with no power-ups slotted,
// whatever its rarity, and keeps the worn one and any with power-ups.
func TestSellBare(t *testing.T) {
	s := openTestStore(t)
	worn := wearNew(t, s, "a", weapon(1, true))
	ult := weapon(0, true)
	ult.Rarity = game.Ultimate
	give(t, s, "a", ult)
	give(t, s, "a", weapon(0, false))
	empty := wop()
	empty.Weapon.PowerUps = nil
	give(t, s, "a", empty)
	slotted := wop()
	slotted.Weapon.PowerUps = []string{"damage"}
	kept := give(t, s, "a", slotted)
	msg, err := s.SellBare("a")
	require.NoError(t, err)
	assert.Contains(t, msg, "Sold 3 weapons")
	left := mine(t, s, "a").Items
	assert.Len(t, left, 2)
	assert.NotNil(t, find(mine(t, s, "a"), worn))
	assert.NotNil(t, find(mine(t, s, "a"), kept))
	_, err = s.SellBare("a")
	_, refused := isRefused(err)
	assert.True(t, refused)
}

// TestSellUnknownAnyRarity: the unidentified bulk sell reaches Ultimate.
func TestSellUnknownAnyRarity(t *testing.T) {
	s := openTestStore(t)
	ult := weapon(0, false)
	ult.Rarity = game.Ultimate
	give(t, s, "a", ult)
	msg, err := s.SellUnknown("a", game.Ultimate)
	require.NoError(t, err)
	assert.Contains(t, msg, "Sold 1 weapon ")

	// An unidentified Weapon of Power sells too (18 Dec 2026, the user).
	wop := weapon(0, true)
	wop.Rarity = game.Mythic
	wop.Weapon.Identified = false
	give(t, s, "a", wop)
	msg, err = s.SellUnknown("a", game.Ancient)
	require.NoError(t, err)
	assert.Contains(t, msg, "Sold 1 weapon ")
}
