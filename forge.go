package main

import (
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// Forge melts copies of one power-up from the bag (none slotted) and some
// slopcoin into a new power-up rolled on a rich chest's odds (M5), or copies
// of one artefact into a new artefact (the Artefact Forge, Season 3, R10).
// recipe is an index into game.ForgeRecipes or game.ArtefactForgeRecipes.
func (s *Store) Forge(user, thing string, recipe int, now time.Time) (string, error) {
	t, ok := game.Things[thing]
	if !ok || (t.Kind != game.KindPowerUp && t.Kind != game.KindArtefact) {
		return "", refuse("Only power-ups and artefacts go in the Forge.")
	}
	recipes, roll := game.ForgeRecipes, game.Forge
	if t.Kind == game.KindArtefact {
		recipes, roll = game.ArtefactForgeRecipes, game.ForgeArtefact
	}
	if recipe < 0 || recipe >= len(recipes) {
		return "", refuse("The Forge doesn't do that.")
	}
	f := recipes[recipe]
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	have, err := items(tx, user, `AND kind = ? AND json_extract(data, '$.thing') = ?`, t.Kind, thing)
	if err != nil {
		return "", err
	}
	if len(have) < f.Melt {
		return "", refuse("The Forge takes %d %s; you have %d.", f.Melt, t.Name, len(have))
	}
	var coins int64
	if err := tx.QueryRow(`SELECT slopcoin FROM users WHERE id = ?`, user).Scan(&coins); err != nil {
		return "", err
	}
	if coins < f.Price {
		return "", refuse("The Forge costs %s slopcoin; you have %s.", commas(f.Price), commas(coins))
	}
	// The newest copies go; the dice come from the newest one's ID, which
	// never repeats.
	melt := have[:f.Melt] // newest first
	var seed int64
	for _, it := range melt {
		seed = max(seed, it.ID)
		if err := deleteItem(tx, it.ID); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(`UPDATE users SET slopcoin = slopcoin - ? WHERE id = ?`, f.Price, user); err != nil {
		return "", err
	}
	if err := ledger(tx, user, now, "coins:spent", f.Price, "forge", 1); err != nil {
		return "", err
	}
	got := roll(rand.New(rand.NewPCG(uint64(seed), rngSalt^0xf0e9e)), f)
	if _, err := addItem(tx, user, got, "the Forge", now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("The Forge melts %d %s into a %s.", f.Melt, t.Name, game.Things[got.Thing].Name), nil
}
