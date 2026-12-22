package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// useMedkit heals the player to full HP, and gets a knocked-out player back
// up (always to full since 15 Dec 2026; it was half unless knocked out).
func useMedkit(tx querier, user string, it StoredItem, now time.Time) (string, error) {
	if err := medkitsAllowed(tx); err != nil {
		return "", err
	}
	v, err := loadVitals(tx, user, now)
	if err != nil {
		return "", err
	}
	if !v.out && v.hp >= float64(v.max) {
		return "", refuse("You're already at full health.")
	}
	hp := float64(v.max) // always to full (half, unless knocked out, until 15 Dec 2026)
	if err := setHP(tx, user, hp, now); err != nil {
		return "", err
	}
	ward := ""
	if v.grid.Has(game.FieldMedic) {
		if _, err := tx.Exec(`UPDATE users SET medic = 1 WHERE id = ?`, user); err != nil {
			return "", err
		}
		ward = " The next attack on you is blocked."
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	if v.out {
		return fmt.Sprintf("Back on your feet at full health (%d HP). Your messages hit the raid boss again.%s", v.max, ward), nil
	}
	return fmt.Sprintf("Patched up: back to full health (%d HP).%s", v.max, ward), nil
}

// Revive uses one of a player's Medkits on a knocked-out friend: back up at
// full HP (16 Dec 2026, review 3).
func (s *Store) Revive(user, friend string, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if friend == user {
		return "", refuse("Use a Medkit from your bag on yourself.")
	}
	if err := medkitsAllowed(tx); err != nil {
		return "", err
	}
	kits, err := items(tx, user, `AND kind = ? AND json_extract(data, '$.thing') = 'medkit'`, game.KindKit)
	if err != nil {
		return "", err
	}
	if len(kits) == 0 {
		return "", refuse("You have no Medkit.")
	}
	name, err := playerName(tx, friend)
	if errors.Is(err, sql.ErrNoRows) {
		return "", refuse("There's nobody by that name.")
	} else if err != nil {
		return "", err
	}
	v, err := loadVitals(tx, friend, now)
	if err != nil {
		return "", err
	}
	if !v.out {
		return "", refuse("%s isn't knocked out.", name)
	}
	if err := setHP(tx, friend, float64(v.max), now); err != nil {
		return "", err
	}
	if idx, _, _, err := currentRaid(tx); err != nil {
		return "", err
	} else if err := raidStat(tx, idx, user, `revives = revives + 1`); err != nil { // Medic (M2)
		return "", err
	}
	if err := deleteItem(tx, kits[len(kits)-1].ID); err != nil {
		return "", err
	}
	me, err := playerName(tx, user)
	if err != nil {
		return "", err
	}
	quiet, err := isQuiet(tx, friend)
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("🩹 %s gets %s back on their feet.", me, name)
	if err := addEventShort(tx, "revive", text, fmt.Sprintf("🩹 %s revived %s", me, name), !quiet, now, user, friend); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("You used a Medkit on %s: back at full health (%d HP).", name, v.max), nil
}

// medkitsAllowed refuses Medkits and revives while a Last Man Standing raid
// boss is up (M3).
func medkitsAllowed(q querier) error {
	if lms, err := lastManUp(q); err != nil || !lms {
		return err
	}
	return refuse("Last Man Standing: no Medkits or revives until this raid boss dies.")
}

// lastManUp says whether the raid boss up has the Last Man Standing mutator.
func lastManUp(q querier) (bool, error) {
	_, _, b, err := currentRaid(q)
	return b.Mutator == game.LastMan, err
}
