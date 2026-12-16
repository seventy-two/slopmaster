package main

// The Slop Exchange: players auction their Weapons of Power to each other.
// A listed weapon leaves the seller's bag until the auction ends. A bid is
// taken from the bidder straight away and handed back if someone outbids
// them, so a winning bid can always be paid.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// Listing rules.
var (
	// ListingHours are the auction lengths a seller can pick.
	ListingHours = []int{1, 6, 12, 24, 48}
)

const (
	// MaxListings is how many auctions one player can have open at once.
	MaxListings = 5
	// MaxPrice caps prices, so a typo can't ask for the moon.
	MaxPrice = 10_000_000
	// LastCall: a bid this close to the end pushes the end back to this far
	// off, so nobody can snipe it in the final second.
	LastCall = 2 * time.Minute
)

// NextBid is the least the next bid can be: the minimum price with no bids,
// otherwise 5% (at least 1) over the current bid.
func NextBid(minPrice, bid int64) int64 {
	if bid == 0 {
		return minPrice
	}
	return bid + max(1, bid/20)
}

// Listable says why a bag item can't go on the Exchange ("" if it can).
func Listable(it StoredItem) string {
	w := it.Weapon
	switch {
	case it.Kind != game.KindWeapon || w == nil || !w.Power:
		return "Only Weapons of Power can go on the Slop Exchange."
	case !w.Identified:
		return "Wear it once first, so buyers can see what it is."
	case it.Equipped:
		return fmt.Sprintf("Take the %s off before listing it.", it.Name())
	}
	return ""
}

// listing is a row of the listings table.
type listing struct {
	ID       int64
	Seller   string
	Item     game.Item
	Source   string
	MinPrice int64
	Buyout   int64
	Bid      int64
	Bidder   string
	Bids     int
	Started  int64
	Ends     int64
	Status   string
}

// ExchangeSource is the source of a weapon bought on the Slop Exchange. Such
// weapons sell to the game for nothing (15 Dec 2026, the user: no buying
// cheap to sell dear) but can be listed again.
const ExchangeSource = "the Slop Exchange"

// sellValue is what the game pays for an item: nothing for one bought on the
// Exchange.
func sellValue(it StoredItem) int64 {
	if it.Source == ExchangeSource {
		return 0
	}
	return game.SellValue(it.Item)
}

const listingCols = `id, seller, data, source, min_price, buyout, bid, bidder, bids, started, ends, status`

func scanListing(row interface{ Scan(...any) error }) (listing, error) {
	var l listing
	var data string
	if err := row.Scan(&l.ID, &l.Seller, &data, &l.Source, &l.MinPrice, &l.Buyout, &l.Bid, &l.Bidder, &l.Bids, &l.Started, &l.Ends, &l.Status); err != nil {
		return l, err
	}
	if err := json.Unmarshal([]byte(data), &l.Item); err != nil {
		return l, fmt.Errorf("listing %d: %w", l.ID, err)
	}
	return l, nil
}

// openListing reads an auction that is still running.
func openListing(q querier, id int64, now time.Time) (listing, error) {
	l, err := scanListing(q.QueryRow(`SELECT `+listingCols+` FROM listings WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (l.Status != "open" || l.Ends <= now.Unix())) {
		return l, refuse("That auction has ended.")
	}
	return l, err
}

func playerName(q querier, user string) (string, error) {
	var name string
	err := q.QueryRow(`SELECT name FROM users WHERE id = ?`, user).Scan(&name)
	return name, err
}

func addCoins(q querier, user string, n int64) error {
	_, err := q.Exec(`UPDATE users SET slopcoin = slopcoin + ? WHERE id = ?`, n, user)
	return err
}

// List puts a Weapon of Power from the bag up for auction: bids from
// minPrice, sold at once to anyone paying buyout (0: no buy-now price),
// for hours hours.
func (s *Store) List(user string, itemID, minPrice, buyout int64, hours int, now time.Time) (string, error) {
	switch {
	case minPrice < 1 || minPrice > MaxPrice:
		return "", refuse("The minimum bid has to be between 1 and %s slopcoin.", commas(MaxPrice))
	case buyout != 0 && (buyout <= minPrice || buyout > MaxPrice):
		return "", refuse("The buy-now price has to be more than the minimum bid.")
	case !slices.Contains(ListingHours, hours):
		return "", refuse("Pick a length: 1, 6, 12, 24 or 48 hours.")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	it, err := item(tx, user, itemID)
	if err != nil {
		return "", err
	}
	if why := Listable(it); why != "" {
		return "", refuse("%s", why)
	}
	var open int
	if err := tx.QueryRow(`SELECT count(*) FROM listings WHERE seller = ? AND status = 'open'`, user).Scan(&open); err != nil {
		return "", err
	}
	if open >= MaxListings {
		return "", refuse("You already have %d auctions running, the most at once.", MaxListings)
	}
	b, _ := json.Marshal(it.Item)
	ends := now.Add(time.Duration(hours) * time.Hour).Unix()
	if _, err := tx.Exec(`INSERT INTO listings (seller, data, source, min_price, buyout, started, ends) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		user, string(b), it.Source, minPrice, buyout, now.Unix(), ends); err != nil {
		return "", err
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	// New listings aren't posted to Discord or noted anywhere (16 Dec 2026,
	// the user): the auction itself shows in the Exchange panel.
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Your %s is on the Slop Exchange for %d hours.", it.Name(), hours), nil
}

// Bid offers amount slopcoin for a listing, taken from the bidder now and
// handed back if they're outbid. A bid at or over the buy-now price buys it
// at that price.
func (s *Store) Bid(user string, id, amount int64, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	l, err := openListing(tx, id, now)
	if err != nil {
		return "", err
	}
	switch {
	case l.Seller == user:
		return "", refuse("You can't bid on your own auction.")
	case l.Bidder == user:
		return "", refuse("You're already the top bidder.")
	}
	if why, err := tierRefusal(tx, user, l); err != nil {
		return "", err
	} else if why != "" {
		return "", refuse("%s", why)
	}
	if l.Buyout > 0 && amount >= l.Buyout {
		return s.buyNow(tx, user, l, now)
	}
	if least := NextBid(l.MinPrice, l.Bid); amount < least {
		return "", refuse("The least you can bid is %s slopcoin.", commas(least))
	}
	if err := s.pay(tx, user, amount); err != nil {
		return "", err
	}
	if l.Bidder != "" {
		if err := addCoins(tx, l.Bidder, l.Bid); err != nil {
			return "", err
		}
	}
	ends := l.Ends
	if last := now.Add(LastCall).Unix(); ends < last {
		ends = last
	}
	if _, err := tx.Exec(`UPDATE listings SET bid = ?, bidder = ?, bids = bids + 1, ends = ? WHERE id = ?`, amount, user, ends, l.ID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("You're the top bidder on the %s at %s slopcoin. It's held until the auction ends, and handed back if you're outbid.", l.Item.Name(), commas(amount)), nil
}

// BuyNow buys a listing at its buy-now price.
func (s *Store) BuyNow(user string, id int64, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	l, err := openListing(tx, id, now)
	if err != nil {
		return "", err
	}
	switch {
	case l.Buyout == 0:
		return "", refuse("That auction has no buy-now price.")
	case l.Seller == user:
		return "", refuse("You can't buy your own weapon.")
	}
	if why, err := tierRefusal(tx, user, l); err != nil {
		return "", err
	} else if why != "" {
		return "", refuse("%s", why)
	}
	return s.buyNow(tx, user, l, now)
}

func (s *Store) buyNow(tx *sql.Tx, user string, l listing, now time.Time) (string, error) {
	// The top bidder buying outright: their bid counts towards it.
	if l.Bidder == user {
		if err := addCoins(tx, user, l.Bid); err != nil {
			return "", err
		}
		l.Bidder, l.Bid = "", 0
	}
	if err := s.pay(tx, user, l.Buyout); err != nil {
		return "", err
	}
	if l.Bidder != "" {
		if err := addCoins(tx, l.Bidder, l.Bid); err != nil {
			return "", err
		}
	}
	l.Bidder, l.Bid = user, l.Buyout
	if err := settle(tx, l, now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Bought the %s for %s slopcoin. It's in your bag.", l.Item.Name(), commas(l.Buyout)), nil
}

// Accept ends the seller's own auction now: sold to the top bidder at their
// bid, or with no bids, the weapon comes back to the bag.
func (s *Store) Accept(user string, id int64, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	l, err := openListing(tx, id, now)
	if err != nil {
		return "", err
	}
	if l.Seller != user {
		return "", refuse("That's not your auction.")
	}
	if err := settle(tx, l, now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	if l.Bidder == "" {
		return fmt.Sprintf("Took the %s off the Exchange; it's back in your bag.", l.Item.Name()), nil
	}
	return fmt.Sprintf("Sold the %s for %s slopcoin.", l.Item.Name(), commas(l.Bid)), nil
}

// pay takes slopcoin from a player, refusing if they haven't enough.
func (s *Store) pay(tx *sql.Tx, user string, n int64) error {
	var coins int64
	if err := tx.QueryRow(`SELECT slopcoin FROM users WHERE id = ?`, user).Scan(&coins); err != nil {
		return err
	}
	if coins < n {
		return refuse("That's %s slopcoin; you have %s.", commas(n), commas(coins))
	}
	_, err := tx.Exec(`UPDATE users SET slopcoin = slopcoin - ? WHERE id = ?`, n, user)
	return err
}

// settle ends an auction: the weapon goes to the top bidder and their bid
// (already taken from them) to the seller, or with no bidder back to the
// seller's bag. Noted in Recent, not posted.
func settle(tx *sql.Tx, l listing, now time.Time) error {
	seller, err := playerName(tx, l.Seller)
	if err != nil {
		return err
	}
	name := l.Item.Name()
	if l.Bidder == "" {
		status := "unsold"
		if l.Ends > now.Unix() {
			status = "withdrawn"
		} else {
			l.Item.Relists++ // a bot halves its price next time
		}
		if _, err := addItem(tx, l.Seller, l.Item, l.Source, now); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE listings SET status = ?, closed = ? WHERE id = ?`, status, now.Unix(), l.ID); err != nil {
			return err
		}
		if status == "withdrawn" {
			return nil
		}
		return addEvent(tx, "exchange", fmt.Sprintf("🏷️ No bids for %s's %s; it's back in their bag.", seller, name), false, now)
	}
	if _, err := addItem(tx, l.Bidder, l.Item, ExchangeSource, now); err != nil {
		return err
	}
	if err := addCoins(tx, l.Seller, l.Bid); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE listings SET status = 'sold', bid = ?, bidder = ?, closed = ? WHERE id = ?`, l.Bid, l.Bidder, now.Unix(), l.ID); err != nil {
		return err
	}
	buyer, err := playerName(tx, l.Bidder)
	if err != nil {
		return err
	}
	return addEvent(tx, "exchange", fmt.Sprintf("🏷️ %s bought %s's %s for %s slopcoin.", buyer, seller, name, commas(l.Bid)), false, now)
}

// SettleExchange ends every auction whose time is up, and says how many.
func (s *Store) SettleExchange(now time.Time) (int, error) {
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM listings WHERE status = 'open' AND ends <= ?`, now.Unix()).Scan(&n); err != nil || n == 0 {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT `+listingCols+` FROM listings WHERE status = 'open' AND ends <= ? ORDER BY ends`, now.Unix())
	if err != nil {
		return 0, err
	}
	var due []listing
	for rows.Next() {
		l, err := scanListing(rows)
		if err != nil {
			rows.Close()
			return 0, err
		}
		due = append(due, l)
	}
	rows.Close()
	for _, l := range due {
		if err := settle(tx, l, now); err != nil {
			return 0, err
		}
	}
	return len(due), tx.Commit()
}

// ListingView is an auction on the Exchange, for the page.
type ListingView struct {
	ID      int64    `json:"id"`
	Item    ItemView `json:"item"`
	Seller  string   `json:"seller"`
	Min     int64    `json:"min"`
	Buyout  int64    `json:"buyout,omitempty"`
	Bid     int64    `json:"bid,omitempty"`
	Bidder  string   `json:"bidder,omitempty"`
	Bids    int      `json:"bids"`
	NextBid int64    `json:"next_bid"`
	Left    int64    `json:"left"` // seconds
	Mine    bool     `json:"mine,omitempty"`
	Leading bool     `json:"leading,omitempty"` // the viewer is the top bidder
	// TooHigh says why the viewer can't bid on it: its tier is past their reach.
	TooHigh string `json:"too_high,omitempty"`
}

// TierReach is how far past their own ladder boss a player can buy on the
// Exchange: a tier up to their boss's number + TierReach (16 Dec 2026, the user).
const TierReach = 15

// tierRefusal says why user can't buy l ("" if they can).
func tierRefusal(q querier, user string, l listing) (string, error) {
	if l.Item.Weapon == nil {
		return "", nil
	}
	var ladder int
	if err := q.QueryRow(`SELECT ladder FROM users WHERE id = ?`, user).Scan(&ladder); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	return tierTooHigh(max(1, l.Item.Weapon.Tier), ladder+1), nil
}

// tierTooHigh is the refusal for a tier-tier weapon to someone on boss boss.
func tierTooHigh(tier, boss int) string {
	if reach := boss + TierReach; tier > reach {
		return fmt.Sprintf("It's tier %d: on boss %d you can buy up to tier %d.", tier, boss, reach)
	}
	return ""
}

// exchange reads the running auctions, ending soonest first.
func (s *Store) exchange(user string, now time.Time) ([]ListingView, error) {
	rows, err := s.db.Query(`SELECT `+listingCols+` FROM listings WHERE status = 'open' AND ends > ? ORDER BY ends`, now.Unix())
	if err != nil {
		return nil, err
	}
	var ls []listing
	for rows.Next() {
		l, err := scanListing(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		ls = append(ls, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Weapons show the DPC they'd have in the viewer's hands.
	level := 1
	if user != "" {
		v, err := loadVitals(s.db, user, now)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		level = max(1, v.level)
	}
	out := []ListingView{}
	for _, l := range ls {
		seller, err := playerName(s.db, l.Seller)
		if err != nil {
			return nil, err
		}
		v := ListingView{ID: l.ID, Item: itemView(StoredItem{Item: l.Item, Source: l.Source}, level), Seller: seller,
			Min: l.MinPrice, Buyout: l.Buyout, Bid: l.Bid, Bids: l.Bids, NextBid: NextBid(l.MinPrice, l.Bid),
			Left: l.Ends - now.Unix(), Mine: user != "" && l.Seller == user, Leading: user != "" && l.Bidder == user}
		v.Item.ID = 0
		if user != "" && !v.Mine {
			if v.TooHigh, err = tierRefusal(s.db, user, l); err != nil {
				return nil, err
			}
		}
		if l.Bidder != "" {
			if v.Bidder, err = playerName(s.db, l.Bidder); err != nil {
				return nil, err
			}
		}
		out = append(out, v)
	}
	return out, nil
}
