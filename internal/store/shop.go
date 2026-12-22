package store

import (
	"fmt"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/help"
)

// Buy buys a thing from the shop with slopcoin.
func (s *Store) Buy(user, thing string, now time.Time) (string, error) {
	return s.BuyMany(user, thing, 1, now)
}

// MaxBuy is the most of one thing you can buy at once.
const MaxBuy = 10

// BuyMany buys n of a thing, all or none; the daily deal only one at a time.
func (s *Store) BuyMany(user, thing string, n int, now time.Time) (string, error) {
	if n < 1 || n > MaxBuy {
		return "", refuse("You can buy 1 to %d at a time.", MaxBuy)
	}
	price := game.Price(thing)
	day := dealDay(now)
	deal := false
	if d, p := game.DailyDeal(day); price == 0 && thing == d {
		price, deal = p, true
	}
	if price == 0 {
		return "", refuse("The shop doesn't sell that.")
	}
	if deal && n > 1 {
		return "", refuse("Today's deal is one each.")
	}
	price *= int64(n)
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var coins int64
	if err := tx.QueryRow(`SELECT slopcoin FROM users WHERE id = ?`, user).Scan(&coins); err != nil {
		return "", err
	}
	name := game.A(game.Things[thing].Name)
	if n > 1 {
		name = fmt.Sprintf("%d × %s", n, game.Things[thing].Name)
	}
	if coins < price {
		return "", refuse("%s costs %s slopcoin; you have %s.", capital(name), help.Commas(price), help.Commas(coins))
	}
	if deal {
		res, err := tx.Exec(`UPDATE users SET deal_day = ? WHERE id = ? AND deal_day != ?`, day, user, day)
		if err != nil {
			return "", err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", refuse("You've had today's deal. A new one comes at midnight (UTC).")
		}
	}
	if _, err := tx.Exec(`UPDATE users SET slopcoin = slopcoin - ? WHERE id = ?`, price, user); err != nil {
		return "", err
	}
	if err := ledger(tx, user, now, "coins:spent", price, "buy:"+thing, int64(n)); err != nil {
		return "", err
	}
	for range n {
		if _, err := addItem(tx, user, game.Item{Kind: game.Things[thing].Kind, Thing: thing}, "the shop", now); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Bought %s for %s slopcoin (%s left).", name, help.Commas(price), help.Commas(coins-price)), nil
}

// dealDay is the day a daily deal is for: the UTC date.
func dealDay(now time.Time) string { return now.UTC().Format("2006-01-02") }
