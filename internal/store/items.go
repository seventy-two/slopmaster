package store

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// StoredItem is an item in a bag, with where it stands.
type StoredItem struct {
	game.Item
	Equipped bool
	Source   string
}

// items reads a player's items matching a condition on the items table.
func items(q querier, user, where string, args ...any) ([]StoredItem, error) {
	rows, err := q.Query(`SELECT id, data, equipped, source FROM items WHERE user = ? `+where+` ORDER BY id DESC`,
		append([]any{user}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredItem
	for rows.Next() {
		var it StoredItem
		var id int64
		var data string
		if err := rows.Scan(&id, &data, &it.Equipped, &it.Source); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &it.Item); err != nil {
			return nil, err
		}
		it.ID = id
		out = append(out, it)
	}
	return out, rows.Err()
}

// item reads one of a player's items, or ErrNotYours.
func item(q querier, user string, id int64) (StoredItem, error) {
	its, err := items(q, user, `AND id = ?`, id)
	if err != nil {
		return StoredItem{}, err
	}
	if len(its) == 0 {
		return StoredItem{}, ErrNotYours
	}
	return its[0], nil
}

// worn is the item a player wears in a slot, or nil.
func worn(q querier, user, slot string) (*StoredItem, error) {
	its, err := items(q, user, `AND equipped = 1 AND slot = ?`, slot)
	if err != nil || len(its) == 0 {
		return nil, err
	}
	return &its[0], nil
}

// wornWeapon is the weapon a player wears, or nil.
func wornWeapon(q querier, user string) (*game.Weapon, error) {
	it, err := worn(q, user, "weapon")
	if err != nil || it == nil {
		return nil, err
	}
	return it.Weapon, nil
}

// addItem puts a new item in a player's bag and notes the drop for their
// timeline (which keeps it after it's used or sold).
func addItem(q querier, user string, it game.Item, source string, at time.Time) (int64, error) {
	if _, err := q.Exec(`INSERT INTO drops (user, kind, rarity, name, source, at) VALUES (?, ?, ?, ?, ?, ?)`,
		user, it.Kind, it.Rarity, it.Name(), source, at.Unix()); err != nil {
		return 0, err
	}
	return putItem(q, user, it, source, at)
}

// putItem puts an item in a player's bag without counting it as a drop:
// Exchange sales and things handed back (events say those).
func putItem(q querier, user string, it game.Item, source string, at time.Time) (int64, error) {
	it.ID = 0
	b, _ := json.Marshal(it)
	res, err := q.Exec(`INSERT INTO items (user, slot, rarity, name, affixes, kind, data, source, at) VALUES (?, ?, ?, ?, '[]', ?, ?, ?, ?)`,
		user, it.Slot(), it.Rarity, it.Name(), it.Kind, string(b), source, at.Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// saveItem writes back an item's details (after identifying, slotting...).
func saveItem(q querier, it game.Item) error {
	id := it.ID
	it.ID = 0
	b, _ := json.Marshal(it)
	_, err := q.Exec(`UPDATE items SET data = ?, name = ? WHERE id = ?`, string(b), it.Name(), id)
	return err
}

func deleteItem(q querier, id int64) error {
	_, err := q.Exec(`DELETE FROM items WHERE id = ?`, id)
	return err
}

// ErrNotYours is returned for an item that isn't the player's.
var ErrNotYours = errors.New("no such item")

// loadout is what a player's worn weapon, level and Slop Grid add up to, and whether
// the weapon is cursed.
func loadout(q querier, user string) (game.Loadout, bool, error) {
	w, err := wornWeapon(q, user)
	if err != nil {
		return game.Loadout{}, false, err
	}
	var xp int64
	if err := q.QueryRow(`SELECT xp FROM users WHERE id = ?`, user).Scan(&xp); err != nil {
		return game.Loadout{}, false, err
	}
	lo := game.LoadoutOf(w)
	lo.LevelMult = game.LevelMult(game.Level(xp))
	g, err := gridOf(q, user)
	if err != nil {
		return game.Loadout{}, false, err
	}
	lo = lo.WithGrid(g)
	return lo, w.Cursed(), nil
}
