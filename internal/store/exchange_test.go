package store

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestListingRules: only power-ups, sane prices and lengths, and a few at once.
func TestListingRules(t *testing.T) {
	s := openTestStore(t)
	gun := give(t, s, "a", wop())
	_, err := s.List("a", gun, 100, 24, t0)
	refused(t, err, "Only power-ups")
	kit := give(t, s, "a", thing("medkit"))
	_, err = s.List("a", kit, 100, 24, t0)
	refused(t, err, "Only power-ups")

	id := give(t, s, "a", thing("megacrit"))
	_, err = s.List("a", id, 0, 24, t0)
	refused(t, err, "price has to be")
	_, err = s.List("a", id, 100, 5, t0)
	refused(t, err, "Pick a length")
	_, err = s.List("b", id, 100, 24, t0)
	assert.ErrorIs(t, err, ErrNotYours)

	assert.True(t, find(mine(t, s, "a"), id).Listable)
	assert.False(t, find(mine(t, s, "a"), gun).Listable)

	for i := 0; i < game.MaxListings; i++ {
		_, err := s.List("a", give(t, s, "a", thing("damage")), 100, 24, t0)
		require.NoError(t, err)
	}
	_, err = s.List("a", id, 100, 24, t0)
	refused(t, err, "things for sale")
}

// TestFixedPrice: listing takes the power-up out of the bag; buying pays
// the seller the price and puts it in the buyer's bag; nothing is posted.
func TestFixedPrice(t *testing.T) {
	s := openTestStore(t)
	setCoins(t, s, "a", 0)
	setCoins(t, s, "b", 1000)
	id := give(t, s, "a", thing("megacrit"))
	name := game.Things["megacrit"].Name

	msg, err := s.List("a", id, 600, 6, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "for 600 slopcoin, for 6 hours")
	assert.False(t, bagHas(t, s, "a", name))

	ls := listingOf(t, s, "b", t0)
	require.Len(t, ls, 1)
	assert.Equal(t, "Name a", ls[0].Seller)
	assert.EqualValues(t, 600, ls[0].Price)
	assert.Equal(t, name, ls[0].Item.Name)
	assert.True(t, listingOf(t, s, "a", t0)[0].Mine)

	_, err = s.BuyListing("a", ls[0].ID, t0)
	refused(t, err, "That's yours")
	setCoins(t, s, "c", 599)
	_, err = s.BuyListing("c", ls[0].ID, t0)
	refused(t, err, "you have 599")

	msg, err = s.BuyListing("b", ls[0].ID, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "for 600 slopcoin")
	assert.EqualValues(t, 400, coins(t, s, "b"))
	assert.EqualValues(t, 600, coins(t, s, "a"))
	assert.True(t, bagHas(t, s, "b", name))
	assert.Empty(t, listingOf(t, s, "b", t0))
	_, err = s.BuyListing("c", ls[0].ID, t0)
	refused(t, err, "no longer for sale")

	// A bought power-up sells to the game at its usual price.
	for _, it := range mine(t, s, "b").Items {
		if it.Thing == "megacrit" {
			assert.Equal(t, game.SellValue(thing("megacrit")), it.Sell)
		}
	}
	es := eventsOf(t, s)
	assert.Equal(t, "🏷️ Name b bought Name a's "+name+" for 600 slopcoin.", es[len(es)-1].Text)
	news, err := s.News(0)
	require.NoError(t, err)
	assert.Empty(t, news, "nothing on the Exchange is posted")
}

// TestWithdrawAndUnsold: the seller can take it back any time; unsold at
// the end, it comes back by itself.
func TestWithdrawAndUnsold(t *testing.T) {
	s := openTestStore(t)
	name := game.Things["damage"].Name
	_, err := s.List("a", give(t, s, "a", thing("damage")), 100, 1, t0)
	require.NoError(t, err)
	lid := listingOf(t, s, "", t0)[0].ID
	_, err = s.Withdraw("b", lid, t0)
	refused(t, err, "not yours")
	msg, err := s.Withdraw("a", lid, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "back in your bag")
	assert.True(t, bagHas(t, s, "a", name))

	for _, it := range mine(t, s, "a").Items {
		if it.Thing == "damage" {
			_, err = s.List("a", it.ID, 100, 1, t0)
			require.NoError(t, err)
		}
	}
	n, err := s.SettleExchange(t0.Add(59 * time.Minute))
	require.NoError(t, err)
	assert.Zero(t, n)
	n, err = s.SettleExchange(t0.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.True(t, bagHas(t, s, "a", name))
	for _, it := range mine(t, s, "a").Items {
		if it.Thing == "damage" {
			assert.Equal(t, 1, it.Relists)
		}
	}
	es := eventsOf(t, s)
	assert.Contains(t, es[len(es)-1].Text, "Nobody bought Name a's")
}

// TestEndWeaponListings: a weapon still up from the auction days goes back
// to its seller and its top bid back to the bidder; power-ups stay.
func TestEndWeaponListings(t *testing.T) {
	s := openTestStore(t)
	setCoins(t, s, "b", 100)
	b, _ := json.Marshal(wop())
	_, err := s.db.Exec(`INSERT INTO listings (seller, data, source, min_price, buyout, bid, bidder, bids, started, ends) VALUES ('a', ?, '', 10, 0, 50, 'b', 1, ?, ?)`,
		string(b), t0.Unix(), t0.Add(time.Hour).Unix())
	require.NoError(t, err)
	_, err = s.List("a", give(t, s, "a", thing("damage")), 100, 24, t0)
	require.NoError(t, err)

	n, err := s.EndWeaponListings(t0)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.True(t, bagHas(t, s, "a", wop().Name()))
	assert.EqualValues(t, 150, coins(t, s, "b"), "the bid handed back")
	ls := listingOf(t, s, "", t0)
	require.Len(t, ls, 1)
	assert.Equal(t, "damage", ls[0].Item.Thing)
	n, err = s.EndWeaponListings(t0)
	require.NoError(t, err)
	assert.Zero(t, n)
}
