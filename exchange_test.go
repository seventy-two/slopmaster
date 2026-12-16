package main

import (
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wop is an identified Weapon of Power, ready to list.
func wop() game.Item {
	it := weapon(3, true, "damage")
	it.Weapon.Identified = true
	return it
}

func coins(t *testing.T, s *Store, user string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, s.db.QueryRow(`SELECT slopcoin FROM users WHERE id = ?`, user).Scan(&n))
	return n
}

func setCoins(t *testing.T, s *Store, user string, n int64) {
	t.Helper()
	require.NoError(t, s.TouchUser(user, "Name "+user))
	_, err := s.db.Exec(`UPDATE users SET slopcoin = ? WHERE id = ?`, n, user)
	require.NoError(t, err)
}

func bagHas(t *testing.T, s *Store, user, name string) bool {
	t.Helper()
	for _, it := range mine(t, s, user).Items {
		if it.Name == name {
			return true
		}
	}
	return false
}

func listingOf(t *testing.T, s *Store, viewer string, at time.Time) []ListingView {
	t.Helper()
	ls, err := s.exchange(viewer, at)
	require.NoError(t, err)
	return ls
}

func TestNextBid(t *testing.T) {
	assert.EqualValues(t, 500, NextBid(500, 0), "no bids: the minimum")
	assert.EqualValues(t, 11, NextBid(5, 10), "at least 1 more")
	assert.EqualValues(t, 1050, NextBid(500, 1000), "5% more")
}

// TestListingRules: only identified, unworn Weapons of Power, sane prices
// and lengths, and a few at once.
func TestListingRules(t *testing.T) {
	s := openTestStore(t)
	plain := give(t, s, "a", weapon(3, false))
	_, err := s.List("a", plain, 100, 0, 24, t0)
	refused(t, err, "Only Weapons of Power")

	unknown := weapon(3, true)
	unid := give(t, s, "a", unknown)
	_, err = s.List("a", unid, 100, 0, 24, t0)
	refused(t, err, "Wear it once first")

	id := give(t, s, "a", wop())
	_, err = s.List("a", id, 0, 0, 24, t0)
	refused(t, err, "minimum bid")
	_, err = s.List("a", id, 100, 100, 24, t0)
	refused(t, err, "more than the minimum")
	_, err = s.List("a", id, 100, 0, 5, t0)
	refused(t, err, "Pick a length")

	_, err = s.List("b", id, 100, 0, 24, t0)
	assert.ErrorIs(t, err, ErrNotYours)

	assert.True(t, find(mine(t, s, "a"), id).Listable)
	assert.False(t, find(mine(t, s, "a"), plain).Listable)

	for i := 0; i < MaxListings; i++ {
		_, err := s.List("a", give(t, s, "a", wop()), 100, 0, 24, t0)
		require.NoError(t, err)
	}
	_, err = s.List("a", id, 100, 0, 24, t0)
	refused(t, err, "auctions running")
}

// TestAuction: listing takes the weapon out of the bag and posts it; bids
// are held and handed back when outbid; the end pays the seller and gives
// the weapon to the top bidder.
func TestAuction(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", wop())
	name := wop().Name()
	setCoins(t, s, "a", 0)
	setCoins(t, s, "b", 1000)
	setCoins(t, s, "c", 1000)

	msg, err := s.List("a", id, 100, 0, 6, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "on the Slop Exchange for 6 hours")
	assert.False(t, bagHas(t, s, "a", name))
	news, err := s.News(0)
	require.NoError(t, err)
	assert.Empty(t, news, "listings aren't posted to Discord")

	ls := listingOf(t, s, "b", t0)
	require.Len(t, ls, 1)
	lid := ls[0].ID
	assert.Equal(t, "Name a", ls[0].Seller)
	assert.EqualValues(t, 100, ls[0].NextBid)
	assert.Equal(t, name, ls[0].Item.Name)

	_, err = s.Bid("a", lid, 500, t0)
	refused(t, err, "your own auction")
	_, err = s.Bid("b", lid, 99, t0)
	refused(t, err, "least you can bid is 100")
	_, err = s.Bid("b", lid, 2000, t0)
	refused(t, err, "you have 1,000")

	_, err = s.Bid("b", lid, 200, t0)
	require.NoError(t, err)
	assert.EqualValues(t, 800, coins(t, s, "b"), "the bid is held")
	_, err = s.Bid("b", lid, 300, t0)
	refused(t, err, "already the top bidder")
	_, err = s.Bid("c", lid, 205, t0)
	refused(t, err, "least you can bid is 210")
	_, err = s.Bid("c", lid, 400, t0)
	require.NoError(t, err)
	assert.EqualValues(t, 1000, coins(t, s, "b"), "outbid: handed back")
	assert.EqualValues(t, 600, coins(t, s, "c"))

	ls = listingOf(t, s, "c", t0)
	assert.True(t, ls[0].Leading)
	assert.Equal(t, "Name c", ls[0].Bidder)
	assert.Equal(t, 2, ls[0].Bids)

	// Not over yet.
	n, err := s.SettleExchange(t0.Add(5 * time.Hour))
	require.NoError(t, err)
	assert.Zero(t, n)
	n, err = s.SettleExchange(t0.Add(6 * time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.EqualValues(t, 400, coins(t, s, "a"))
	assert.True(t, bagHas(t, s, "c", name))
	assert.Empty(t, listingOf(t, s, "c", t0.Add(6*time.Hour)))
	_, err = s.Bid("b", lid, 900, t0.Add(6*time.Hour))
	refused(t, err, "has ended")
	es := eventsOf(t, s)
	assert.Equal(t, "🏷️ Name c bought Name a's "+name+" for 400 slopcoin.", es[len(es)-1].Text)
	news, err = s.News(0)
	require.NoError(t, err)
	assert.Empty(t, news, "nothing on the Exchange is posted")
}

// TestBuyNowAndAccept: buy-now pays the price and refunds the top bidder; a
// bid over it buys at it; the seller can take the current bid early, or take
// an unbid weapon back.
func TestBuyNowAndAccept(t *testing.T) {
	s := openTestStore(t)
	setCoins(t, s, "a", 0)
	setCoins(t, s, "b", 1000)
	setCoins(t, s, "c", 1000)
	list := func(buyout int64) int64 {
		_, err := s.List("a", give(t, s, "a", wop()), 100, buyout, 24, t0)
		require.NoError(t, err)
		ls := listingOf(t, s, "", t0)
		return ls[len(ls)-1].ID
	}

	one := list(500)
	_, err := s.Bid("b", one, 150, t0)
	require.NoError(t, err)
	msg, err := s.BuyNow("c", one, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "for 500 slopcoin")
	assert.EqualValues(t, 1000, coins(t, s, "b"))
	assert.EqualValues(t, 500, coins(t, s, "c"))
	assert.EqualValues(t, 500, coins(t, s, "a"))

	// A bought weapon sells for 50 (and can go back on sale).
	st, err := s.State("c", t0)
	require.NoError(t, err)
	var bought ItemView
	for _, it := range st.Me.Items {
		if it.Kind == game.KindWeapon {
			bought = it
		}
	}
	assert.EqualValues(t, ExchangeSellValue, bought.Sell)
	assert.True(t, bought.Listable)
	msg, err = s.Sell("c", bought.ID)
	require.NoError(t, err)
	assert.Contains(t, msg, "for 50 slopcoin")
	assert.EqualValues(t, 550, coins(t, s, "c"))

	two := list(300)
	_, err = s.Bid("b", two, 120, t0)
	require.NoError(t, err)
	_, err = s.Bid("b", two, 999, t0)
	refused(t, err, "already the top bidder")
	msg, err = s.BuyNow("b", two, t0)
	require.NoError(t, err, "the top bidder can still buy it outright")
	assert.Contains(t, msg, "for 300")
	assert.EqualValues(t, 700, coins(t, s, "b"))

	three := list(300)
	_, err = s.Bid("c", three, 450, t0)
	require.NoError(t, err)
	assert.EqualValues(t, 250, coins(t, s, "c"), "a bid over the buy-now price pays the price")

	four := list(0)
	_, err = s.BuyNow("b", four, t0)
	refused(t, err, "no buy-now price")
	_, err = s.Accept("b", four, t0)
	refused(t, err, "not your auction")
	msg, err = s.Accept("a", four, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "back in your bag")

	five := list(0)
	_, err = s.Bid("b", five, 250, t0)
	require.NoError(t, err)
	before := coins(t, s, "a")
	msg, err = s.Accept("a", five, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "for 250")
	assert.EqualValues(t, before+250, coins(t, s, "a"))
}

// TestLastCall: a bid in the final minutes pushes the end back.
func TestLastCall(t *testing.T) {
	s := openTestStore(t)
	setCoins(t, s, "b", 1000)
	_, err := s.List("a", give(t, s, "a", wop()), 100, 0, 1, t0)
	require.NoError(t, err)
	lid := listingOf(t, s, "", t0)[0].ID
	late := t0.Add(59 * time.Minute)
	_, err = s.Bid("b", lid, 100, late)
	require.NoError(t, err)
	assert.EqualValues(t, int64(LastCall/time.Second), listingOf(t, s, "", late)[0].Left)
	n, err := s.SettleExchange(t0.Add(time.Hour))
	require.NoError(t, err)
	assert.Zero(t, n, "still open")
}

// TestUnsoldComesBack: no bids by the end, back to the seller's bag.
func TestUnsoldComesBack(t *testing.T) {
	s := openTestStore(t)
	_, err := s.List("a", give(t, s, "a", wop()), 100, 0, 1, t0)
	require.NoError(t, err)
	_, err = s.SettleExchange(t0.Add(time.Hour))
	require.NoError(t, err)
	assert.True(t, bagHas(t, s, "a", wop().Name()))
	es := eventsOf(t, s)
	assert.Contains(t, es[len(es)-1].Text, "No bids for Name a's")
}

// TestExchangeRetiers: a listed weapon shows no tier and the DPC it would
// have at the viewer's tier; a sale sets the lower of the buyer's tier and
// its own, so relisting never raises it.
func TestExchangeRetiers(t *testing.T) {
	s := openTestStore(t)
	hi := wop()
	hi.Weapon.Tier = 40
	id := give(t, s, "a", hi)
	setCoins(t, s, "b", 10000)
	_, err := s.db.Exec(`UPDATE users SET ladder = 4 WHERE id = 'b'`)
	require.NoError(t, err)
	_, err = s.List("a", id, 100, 500, 6, t0)
	require.NoError(t, err)
	ls := listingOf(t, s, "b", t0)
	require.Len(t, ls, 1)
	assert.Zero(t, ls[0].Item.Tier, "no tier on the Exchange")
	_, err = s.BuyNow("b", ls[0].ID, t0)
	require.NoError(t, err)
	st, err := s.State("b", t0)
	require.NoError(t, err)
	for _, it := range st.Me.Items {
		if it.Kind == game.KindWeapon {
			assert.Equal(t, 5, it.Tier, "boss 5's tier")
			assert.Equal(t, ls[0].Item.DPC, it.DPC, "the DPC it showed")
			id = it.ID
		}
	}
	// Relisted and bought by someone on boss 9: still tier 5.
	_, err = s.List("b", id, 100, 500, 6, t0)
	require.NoError(t, err)
	setCoins(t, s, "c", 10000)
	_, err = s.db.Exec(`UPDATE users SET ladder = 8 WHERE id = 'c'`)
	require.NoError(t, err)
	_, err = s.BuyNow("c", listingOf(t, s, "c", t0)[0].ID, t0)
	require.NoError(t, err)
	st, err = s.State("c", t0)
	require.NoError(t, err)
	for _, it := range st.Me.Items {
		if it.Kind == game.KindWeapon {
			assert.Equal(t, 5, it.Tier, "a sale never raises a tier")
		}
	}
}
