package main

// The Slop Exchange: players sell power-ups to each other at a fixed price
// (19 Dec 2026, the user; it was an auction of Weapons of Power until then).
// A listed power-up leaves the seller's bag until someone buys it, the
// seller takes it back, or the listing runs out.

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
	// ListingHours are the listing lengths a seller can pick.
	ListingHours = []int{1, 6, 12, 24, 48}
)

const (
	// MaxListings is how many listings one player can have open at once.
	MaxListings = 10
	// MaxPrice caps prices, so a typo can't ask for the moon.
	MaxPrice = 10_000_000
)

// Listable says why a bag item can't go on the Exchange ("" if it can).
func Listable(it StoredItem) string {
	if it.Kind != game.KindPowerUp {
		return "Only power-ups can go on the Slop Exchange."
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

// ExchangeSource is the source of an item bought on the Slop Exchange. A
// weapon bought there (before 19 Dec 2026) sells to the game for
// ExchangeSellValue.
const ExchangeSource = "the Slop Exchange"

// ExchangeSellValue is what the game pays for a weapon bought on the Exchange.
const ExchangeSellValue = 50

// sellValue is what the game pays for an item: ExchangeSellValue for a
// weapon bought on the Exchange.
func sellValue(it StoredItem) int64 {
	if it.Source == ExchangeSource && it.Kind == game.KindWeapon {
		return ExchangeSellValue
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

// openListing reads a listing that is still up.
func openListing(q querier, id int64, now time.Time) (listing, error) {
	l, err := scanListing(q.QueryRow(`SELECT `+listingCols+` FROM listings WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (l.Status != "open" || l.Ends <= now.Unix())) {
		return l, refuse("That's no longer for sale.")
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

// List puts a power-up from the bag up for sale at price slopcoin for
// hours hours.
func (s *Store) List(user string, itemID, price int64, hours int, now time.Time) (string, error) {
	switch {
	case price < 1 || price > MaxPrice:
		return "", refuse("The price has to be between 1 and %s slopcoin.", commas(MaxPrice))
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
		return "", refuse("You already have %d things for sale, the most at once.", MaxListings)
	}
	b, _ := json.Marshal(it.Item)
	ends := now.Add(time.Duration(hours) * time.Hour).Unix()
	// The price is kept in both min_price and buyout (columns from the auctions).
	if _, err := tx.Exec(`INSERT INTO listings (seller, data, source, min_price, buyout, started, ends) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		user, string(b), it.Source, price, price, now.Unix(), ends); err != nil {
		return "", err
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Your %s is on the Slop Exchange for %s slopcoin, for %d hours.", it.Name(), commas(price), hours), nil
}

// BuyListing buys a listing at its price.
func (s *Store) BuyListing(user string, id int64, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	l, err := openListing(tx, id, now)
	if err != nil {
		return "", err
	}
	if l.Seller == user {
		return "", refuse("That's yours: take it back instead.")
	}
	if err := s.pay(tx, user, l.MinPrice); err != nil {
		return "", err
	}
	if _, err := addItem(tx, user, l.Item, ExchangeSource, now); err != nil {
		return "", err
	}
	if err := addCoins(tx, l.Seller, l.MinPrice); err != nil {
		return "", err
	}
	if err := ledger(tx, l.Seller, now, "coins:earned", l.MinPrice); err != nil {
		return "", err
	}
	if err := ledger(tx, user, now, "coins:spent", l.MinPrice); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE listings SET status = 'sold', bid = ?, bidder = ?, closed = ? WHERE id = ?`, l.MinPrice, user, now.Unix(), l.ID); err != nil {
		return "", err
	}
	buyer, err := playerName(tx, user)
	if err != nil {
		return "", err
	}
	seller, err := playerName(tx, l.Seller)
	if err != nil {
		return "", err
	}
	if err := addEvent(tx, "exchange", fmt.Sprintf("🏷️ %s bought %s's %s for %s slopcoin.", buyer, seller, l.Item.Name(), commas(l.MinPrice)), false, now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Bought the %s for %s slopcoin. It's in your bag.", l.Item.Name(), commas(l.MinPrice)), nil
}

// Withdraw takes the seller's own listing down: the power-up comes back to
// their bag.
func (s *Store) Withdraw(user string, id int64, now time.Time) (string, error) {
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
		return "", refuse("That's not yours.")
	}
	if err := unlist(tx, l, "withdrawn", now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Took the %s off the Exchange; it's back in your bag.", l.Item.Name()), nil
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

// unlist ends a listing without a sale: the item goes back to the seller's
// bag, and a top bid left from the old auctions goes back to its bidder.
func unlist(q querier, l listing, status string, now time.Time) error {
	if status == "unsold" {
		l.Item.Relists++ // a bot halves its price next time
	}
	if _, err := addItem(q, l.Seller, l.Item, l.Source, now); err != nil {
		return err
	}
	if l.Bidder != "" && l.Bid > 0 {
		if err := addCoins(q, l.Bidder, l.Bid); err != nil {
			return err
		}
	}
	_, err := q.Exec(`UPDATE listings SET status = ?, closed = ? WHERE id = ?`, status, now.Unix(), l.ID)
	return err
}

// SettleExchange ends every listing whose time is up (the item goes back to
// its seller), and says how many.
func (s *Store) SettleExchange(now time.Time) (int, error) {
	return s.endListings(`ends <= ?`, now.Unix(), "unsold", now)
}

// endListings ends the open listings matching where (with one argument).
func (s *Store) endListings(where string, arg any, status string, now time.Time) (int, error) {
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM listings WHERE status = 'open' AND `+where, arg).Scan(&n); err != nil || n == 0 {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT `+listingCols+` FROM listings WHERE status = 'open' AND `+where+` ORDER BY ends`, arg)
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
		if err := unlist(tx, l, status, now); err != nil {
			return 0, err
		}
		if status == "unsold" {
			seller, err := playerName(tx, l.Seller)
			if err != nil {
				return 0, err
			}
			if err := addEvent(tx, "exchange", fmt.Sprintf("🏷️ Nobody bought %s's %s; it's back in their bag.", seller, l.Item.Name()), false, now); err != nil {
				return 0, err
			}
		}
	}
	return len(due), tx.Commit()
}

// EndWeaponListings takes every weapon still on the Exchange back to its
// seller and refunds any bid on it: weapons left the Exchange on 19 Dec 2026.
// Runs at start-up; does nothing once they're all gone.
func (s *Store) EndWeaponListings(now time.Time) (int, error) {
	return s.endListings(`json_extract(data, '$.kind') != ?`, string(game.KindPowerUp), "withdrawn", now)
}

// ListingView is a listing on the Exchange, for the page.
type ListingView struct {
	ID     int64    `json:"id"`
	Item   ItemView `json:"item"`
	Seller string   `json:"seller"`
	Price  int64    `json:"price"`
	Left   int64    `json:"left"` // seconds
	Mine   bool     `json:"mine,omitempty"`
}

// exchange reads the open listings, cheapest first within each power-up.
func (s *Store) exchange(user string, now time.Time) ([]ListingView, error) {
	rows, err := s.db.Query(`SELECT `+listingCols+` FROM listings WHERE status = 'open' AND ends > ? ORDER BY json_extract(data, '$.thing'), min_price, ends`, now.Unix())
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
	out := []ListingView{}
	for _, l := range ls {
		seller, err := playerName(s.db, l.Seller)
		if err != nil {
			return nil, err
		}
		v := ListingView{ID: l.ID, Item: itemView(StoredItem{Item: l.Item, Source: l.Source}, 1), Seller: seller,
			Price: l.MinPrice, Left: l.Ends - now.Unix(), Mine: user != "" && l.Seller == user}
		v.Item.ID = 0
		out = append(out, v)
	}
	return out, nil
}
