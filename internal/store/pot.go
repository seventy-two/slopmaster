package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/help"
)

// The Melting Pot (Season 3, 20 Dec 2026, the user's design; it replaces the
// Forge): power-ups, or in the second pot artefacts, go in from the bag for
// points (game.PotPoints) and Melt empties a pot into the best chest its
// points reach (game.PowerUpPot, game.ArtefactPot).

// potKinds is what each pot takes, in the panel's order.
var potKinds = []game.Kind{game.KindPowerUp, game.KindArtefact, game.KindWeapon}

// potTiers is a pot's chests.
func potTiers(kind game.Kind) []game.PotTier {
	switch kind {
	case game.KindArtefact:
		return game.ArtefactPot
	case game.KindWeapon:
		return game.WeaponPot
	}
	return game.PowerUpPot
}

// pot reads a player's pot of a kind: its points and how many things are in it.
func pot(q querier, user string, kind game.Kind) (points, n int, err error) {
	err = q.QueryRow(`SELECT points, n FROM pots WHERE user = ? AND kind = ?`, user, kind).Scan(&points, &n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return points, n, err
}

// PotAdd puts up to n copies of a power-up or artefact from the bag into its
// pot (n <= 0: every copy). Slotted power-ups and running artefacts are not
// in the bag, so never go in.
func (s *Store) PotAdd(user, thing string, n int, now time.Time) (string, error) {
	t, ok := game.Things[thing]
	pts := game.PotPoints(thing)
	if !ok || pts == 0 || (t.Kind != game.KindPowerUp && t.Kind != game.KindArtefact) {
		return "", refuse("Only power-ups and artefacts go in the Melting Pot.")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	have, err := items(tx, user, `AND kind = ? AND json_extract(data, '$.thing') = ?`, t.Kind, thing)
	if err != nil {
		return "", err
	}
	if len(have) == 0 {
		return "", refuse("You have no %s.", t.Name)
	}
	have = slices.DeleteFunc(have, func(it StoredItem) bool { return it.NoPot })
	if len(have) == 0 {
		return "", refuse("Your %s came out of the pot, so it can't go back in.", t.Name)
	}
	if n <= 0 || n > len(have) {
		n = len(have)
	}
	for _, it := range have[:n] { // the newest go first
		if err := deleteItem(tx, it.ID); err != nil {
			return "", err
		}
	}
	total, err := fillPot(tx, user, t.Kind, n*pts, n)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d %s into the pot for %s points (%s in all).", n, t.Name, help.Commas(int64(n*pts)), help.Commas(int64(total))), nil
}

// fillPot adds points for n things to a pot and gives its new total.
func fillPot(q querier, user string, kind game.Kind, points, n int) (int, error) {
	if _, err := q.Exec(`INSERT INTO pots (user, kind, points, n) VALUES (?, ?, ?, ?)
		ON CONFLICT (user, kind) DO UPDATE SET points = points + excluded.points, n = n + excluded.n`,
		user, kind, points, n); err != nil {
		return 0, err
	}
	total, _, err := pot(q, user, kind)
	return total, err
}

// PotWeapons puts weapons from the bag into the weapon pot: the one with the
// ID (and whatever is slotted into it), or with ID 0 every one without
// power-ups up to a rarity, identified or not. The worn weapon never goes in.
func (s *Store) PotWeapons(user string, id int64, upTo game.Rarity) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	all, err := items(tx, user, `AND kind = ? AND equipped = 0`, game.KindWeapon)
	if err != nil {
		return "", err
	}
	n, points := 0, 0
	for _, it := range all {
		if id != 0 && it.ID != id || id == 0 && (it.Weapon == nil || len(it.Weapon.PowerUps) > 0 || it.Rarity > upTo) {
			continue
		}
		pts := game.PotPointsOf(it.Item)
		if pts == 0 {
			if id != 0 {
				return "", refuse("That weapon came out of the pot, so it can't go back in.")
			}
			continue
		}
		if err := deleteItem(tx, it.ID); err != nil {
			return "", err
		}
		n++
		points += pts
	}
	if n == 0 {
		if id != 0 {
			return "", refuse("That weapon isn't in your bag.")
		}
		return "", refuse("No weapons without power-ups up to %s to put in the pot.", upTo)
	}
	total, err := fillPot(tx, user, game.KindWeapon, points, n)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	what := "1 weapon"
	if n > 1 {
		what = fmt.Sprintf("%d weapons", n)
	}
	return fmt.Sprintf("%s into the pot for %s points (%s in all).", what, help.Commas(int64(points)), help.Commas(int64(total))), nil
}

// PotMelt empties a pot into game.PotChests of the best chest its points reach (with their keys,
// for the cheapest). Points past that chest are lost.
func (s *Store) PotMelt(user string, kind game.Kind, now time.Time) (string, error) {
	if !slices.Contains(potKinds, kind) {
		return "", refuse("There's no such pot.")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	points, _, err := pot(tx, user, kind)
	if err != nil {
		return "", err
	}
	tiers := potTiers(kind)
	tier, ok := game.PotTierFor(tiers, points)
	if !ok {
		return "", refuse("The pot needs %d points to make a chest; it has %d.", tiers[0].Points, points)
	}
	if _, err := tx.Exec(`DELETE FROM pots WHERE user = ? AND kind = ?`, user, kind); err != nil {
		return "", err
	}
	got := []string{tier.Chest}
	if tier.Key != "" {
		got = append(got, tier.Key)
	}
	for _, id := range got {
		for range game.PotChests {
			if _, err := addItem(tx, user, game.Item{Kind: game.Things[id].Kind, Thing: id, NoPot: true}, "the Melting Pot", now); err != nil {
				return "", err
			}
		}
	}
	if err := ledger(tx, user, now, "forge", 1); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("The pot melts %s points into %d %ss", help.Commas(int64(points)), game.PotChests, tier.Name)
	if tier.Key != "" {
		msg += fmt.Sprintf(" and %d %ss", game.PotChests, game.Things[tier.Key].Name)
	}
	return msg + ".", nil
}

// PotView is one of a player's pots for its panel.
type PotView struct {
	Kind   game.Kind      `json:"kind"`
	Points int            `json:"points"`
	N      int            `json:"n"`
	Tiers  []game.PotTier `json:"tiers"`
	Makes  int            `json:"makes"` // chests a melt
}

// potViews is a player's pots, in potKinds order.
func potViews(q querier, user string) ([]PotView, error) {
	var out []PotView
	for _, k := range potKinds {
		pts, n, err := pot(q, user, k)
		if err != nil {
			return nil, err
		}
		out = append(out, PotView{Kind: k, Points: pts, N: n, Tiers: potTiers(k), Makes: game.PotChests})
	}
	return out, nil
}
