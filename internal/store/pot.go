package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/help"
)

// The Melting Pot (Season 3, 20 Dec 2026, the user's design; it replaces the
// Forge): power-ups, or in the second pot artefacts, go in from the bag for
// points (game.PotPoints) and Melt empties a pot into the best chest its
// points reach (game.PowerUpPot, game.ArtefactPot).

// potTiers is a pot's chests: kind is game.KindPowerUp or game.KindArtefact.
func potTiers(kind game.Kind) []game.PotTier {
	if kind == game.KindArtefact {
		return game.ArtefactPot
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
	if n <= 0 || n > len(have) {
		n = len(have)
	}
	for _, it := range have[:n] { // the newest go first
		if err := deleteItem(tx, it.ID); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(`INSERT INTO pots (user, kind, points, n) VALUES (?, ?, ?, ?)
		ON CONFLICT (user, kind) DO UPDATE SET points = points + excluded.points, n = n + excluded.n`,
		user, t.Kind, n*pts, n); err != nil {
		return "", err
	}
	total, _, err := pot(tx, user, t.Kind)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d %s into the pot for %s points (%s in all).", n, t.Name, help.Commas(int64(n*pts)), help.Commas(int64(total))), nil
}

// PotMelt empties a pot into the best chest its points reach (with its key,
// for the cheapest). Points past that chest are lost.
func (s *Store) PotMelt(user string, kind game.Kind, now time.Time) (string, error) {
	if kind != game.KindPowerUp && kind != game.KindArtefact {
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
		if _, err := addItem(tx, user, game.Item{Kind: game.Things[id].Kind, Thing: id}, "the Melting Pot", now); err != nil {
			return "", err
		}
	}
	if err := ledger(tx, user, now, "forge", 1); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("The pot melts %s points into a %s", help.Commas(int64(points)), tier.Name)
	if tier.Key != "" {
		msg += " and its " + game.Things[tier.Key].Name
	}
	return msg + ".", nil
}

// PotView is one of a player's pots for its panel.
type PotView struct {
	Kind   game.Kind      `json:"kind"`
	Points int            `json:"points"`
	N      int            `json:"n"`
	Tiers  []game.PotTier `json:"tiers"`
}

// potViews is a player's two pots, power-ups first.
func potViews(q querier, user string) ([]PotView, error) {
	var out []PotView
	for _, k := range []game.Kind{game.KindPowerUp, game.KindArtefact} {
		pts, n, err := pot(q, user, k)
		if err != nil {
			return nil, err
		}
		out = append(out, PotView{Kind: k, Points: pts, N: n, Tiers: potTiers(k)})
	}
	return out, nil
}
