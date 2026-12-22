package store

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// openChest opens a chest with its key, using both up. A chest with no Key
// (the Welcome Pack) just opens.
func openChest(tx querier, user string, it StoredItem, now time.Time) (string, error) {
	chest := game.Things[it.Thing]
	used := []int64{it.ID}
	if chest.Key != "" {
		keys, err := items(tx, user, `AND kind = ? AND json_extract(data, '$.thing') = ?`, game.KindKey, chest.Key)
		if err != nil {
			return "", err
		}
		if len(keys) == 0 {
			return "", refuse("You need %s to open the %s.", game.A(game.Things[chest.Key].Name), chest.Name)
		}
		used = append(used, keys[len(keys)-1].ID)
	}
	rng := rand.New(rand.NewPCG(uint64(it.ID), rngSalt^0xc4e57))
	var got []string
	tier, err := tierOf(tx, user)
	if err != nil {
		return "", err
	}
	lo, _, err := loadout(tx, user)
	if err != nil {
		return "", err
	}
	for _, c := range game.OpenChest(rng, it.Thing, tier, game.LadderLuck(tier-1)+lo.Trophy) {
		c.NoPot = it.NoPot // a pot crate's gun stays out of the pot
		if _, err := addItem(tx, user, c, "a "+chest.Name, now); err != nil {
			return "", err
		}
		got = append(got, c.Name())
	}
	back := ""
	if chest.Key != "" && lo.Grid.Has(game.Locksmith) && rng.Float64() < game.LocksmithChance {
		used = used[:1] // the chest goes, the key stays
		back = fmt.Sprintf(" The %s isn't even scratched: you keep it.", game.Things[chest.Key].Name)
	}
	for _, id := range used {
		if err := deleteItem(tx, id); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("The %s held: %s.%s", chest.Name, strings.Join(got, ", "), back), nil
}
