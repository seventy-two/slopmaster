package store

import (
	"fmt"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/help"
)

// SellUnknown is the bag's rarity-filtered sell: every weapon with no
// power-ups slotted up to a rarity, identified or not (18 Dec 2026, the
// user; it sold only unidentified ones before).
func (s *Store) SellUnknown(user string, upTo game.Rarity) (string, error) {
	return s.sellBare(user, upTo)
}

// SellBare sells every weapon in the bag with no power-ups slotted, whatever
// its rarity or tier, for one total (17 Dec 2026). The worn weapon stays.
func (s *Store) SellBare(user string) (string, error) {
	return s.sellBare(user, game.Ultimate)
}

func (s *Store) sellBare(user string, upTo game.Rarity) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	all, err := items(tx, user, `AND kind = ? AND equipped = 0`, game.KindWeapon)
	if err != nil {
		return "", err
	}
	g, err := gridOf(tx, user)
	if err != nil {
		return "", err
	}
	var n int
	var coins int64
	for _, it := range all {
		if it.Weapon == nil || len(it.Weapon.PowerUps) > 0 || it.Rarity > upTo {
			continue
		}
		if err := deleteItem(tx, it.ID); err != nil {
			return "", err
		}
		n++
		coins += sellValue(it, g)
	}
	if n == 0 {
		if upTo < game.Ultimate {
			return "", refuse("You have no weapons up to %s to sell. Ones with power-ups in are left out.", upTo)
		}
		return "", refuse("You have no weapons to sell. Ones with power-ups in are left out.")
	}
	var total int64
	if err := tx.QueryRow(`UPDATE users SET slopcoin = slopcoin + ? WHERE id = ? RETURNING slopcoin`, coins, user).Scan(&total); err != nil {
		return "", err
	}
	// Selling takes no time from the caller; the ledger's day is today's.
	if err := ledger(tx, user, time.Now(), "coins:earned", coins); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Sold %d weapon%s for %s slopcoin (%s in all).", n, plural(n), help.Commas(coins), help.Commas(total)), nil
}

// Sell sells an item from the bag for slopcoin.
func (s *Store) Sell(user string, itemID int64) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	it, err := item(tx, user, itemID)
	if err != nil {
		return "", err
	}
	if it.Equipped {
		return "", refuse("Take the %s off before selling it.", it.Name())
	}
	g, err := gridOf(tx, user)
	if err != nil {
		return "", err
	}
	coins := sellValue(it, g)
	if coins <= 0 && it.Source != ExchangeSource {
		return "", refuse("Pets aren't for sale.")
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	var total int64
	if err := tx.QueryRow(`UPDATE users SET slopcoin = slopcoin + ? WHERE id = ? RETURNING slopcoin`, coins, user).Scan(&total); err != nil {
		return "", err
	}
	// Selling takes no time from the caller; the ledger's day is today's.
	if err := ledger(tx, user, time.Now(), "coins:earned", coins); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Sold the %s for %s slopcoin (%s in all).", it.Name(), help.Commas(coins), help.Commas(total)), nil
}

// sellValue is what the game pays a player with a Slop Grid for an item: ExchangeSellValue for a
// weapon bought on the Exchange.
func sellValue(it StoredItem, g game.Grid) int64 {
	if it.Source == ExchangeSource && it.Kind == game.KindWeapon {
		return ExchangeSellValue
	}
	return g.SellValue(it.Item)
}
