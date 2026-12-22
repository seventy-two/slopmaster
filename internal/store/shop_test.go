package store

import (
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuyMany: five or ten at once, all or none.
func TestBuyMany(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	_, err := s.db.Exec(`UPDATE users SET slopcoin = 320`)
	require.NoError(t, err)
	msg, err := s.BuyMany("a", "redkey", 5, t0)
	require.NoError(t, err)
	assert.Equal(t, "Bought 5 × Red Key for 250 slopcoin (70 left).", msg)
	_, err = s.BuyMany("a", "redkey", 5, t0)
	assert.ErrorContains(t, err, "5 × Red Key costs 250 slopcoin; you have 70")
	for _, n := range []int{0, -5, MaxBuy + 1} {
		_, err = s.BuyMany("a", "redkey", n, t0)
		assert.ErrorContains(t, err, "1 to 10 at a time")
	}
	deal, _ := game.DailyDeal(dealDay(t0))
	_, err = s.db.Exec(`UPDATE users SET slopcoin = 100000000`)
	require.NoError(t, err)
	_, err = s.BuyMany("a", deal, 5, t0)
	assert.ErrorContains(t, err, "one each")
	st, err := s.State("a", t0)
	require.NoError(t, err)
	assert.Len(t, st.Me.Items, 5)
}

func TestShop(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	_, err := s.db.Exec(`UPDATE users SET slopcoin = 320`)
	require.NoError(t, err)

	msg, err := s.Buy("a", "medkit", t0)
	require.NoError(t, err)
	assert.Equal(t, "Bought a Medkit for 250 slopcoin (70 left).", msg)
	_, err = s.Buy("a", "gold", t0)
	assert.ErrorContains(t, err, "costs 300 slopcoin; you have 70")
	_, err = s.Buy("a", "vorpal", t0)
	assert.ErrorContains(t, err, "doesn't sell that")

	st, err := s.State("a", t0)
	require.NoError(t, err)
	assert.Equal(t, int64(70), st.Me.Slopcoin)
	require.Len(t, st.Me.Items, 1)
	assert.Equal(t, "the shop", st.Me.Items[0].Source)
	assert.Len(t, st.Shop, len(game.Shop)+1, "and the daily deal")
	assert.True(t, st.Shop[len(st.Shop)-1].Deal)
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

// TestShopSellsExtractors (T9).
func TestShopSellsExtractors(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	setCoins(t, s, "a", 46000)
	_, err := s.Buy("a", "extractor", t0)
	require.NoError(t, err)
	assert.True(t, bagHas(t, s, "a", "Extractor"))
	assert.Equal(t, int64(1000), coins(t, s, "a"))
}
