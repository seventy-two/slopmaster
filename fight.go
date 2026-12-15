package main

import (
	"database/sql"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// vitals is a player's level and hit points at a moment.
type vitals struct {
	level, max int
	hp         float64
	out        bool  // knocked out of the current raid
	backIn     int64 // seconds until a knockout wears off
}

func loadVitals(q querier, user string, now time.Time) (vitals, error) {
	var xp, hpAt, boostTo int64
	var hp float64
	var out bool
	err := q.QueryRow(`SELECT xp, hp, hp_at, out, COALESCE((SELECT until FROM effects WHERE user = users.id AND kind = ?), 0) FROM users WHERE id = ?`,
		game.EffectRegen, user).Scan(&xp, &hp, &hpAt, &out, &boostTo)
	if err != nil {
		return vitals{}, err
	}
	return vitalsOf(xp, hp, hpAt, out, boostTo, now), nil
}

// vitalsOf works out a player's vitals; boostTo is when their Booster ends
// (0: none).
func vitalsOf(xp int64, hp float64, hpAt int64, out bool, boostTo int64, now time.Time) vitals {
	v := vitals{level: game.Level(xp), out: game.StillOut(out, hpAt, now.Unix())}
	v.max = game.MaxHP(v.level)
	v.hp = game.HPNowBoosted(hp, hpAt, now.Unix(), v.max, out, boostTo-game.EffectSeconds(game.EffectRegen), boostTo)
	if v.out {
		v.backIn = hpAt + game.KnockoutSeconds - now.Unix()
	}
	return v
}

// setHP stores a player's hit points as of now (regeneration counts on
// from there). At 0 they're knocked out.
func setHP(q querier, user string, hp float64, now time.Time) error {
	out := hp <= 0
	if _, err := q.Exec(`UPDATE users SET hp = ?, hp_at = ?, out = ? WHERE id = ?`, math.Max(0, hp), now.Unix(), boolInt(out), user); err != nil {
		return err
	}
	if !out {
		return nil
	}
	// Knocked out: every artefact running stops (15 Dec 2026, the user).
	if _, err := q.Exec(`DELETE FROM effects WHERE user = ?`, user); err != nil {
		return err
	}
	_, err := q.Exec(`UPDATE users SET boost = 1, boost_until = 0 WHERE id = ?`, user)
	return err
}

// heal adds hit points to a player who isn't knocked out.
func heal(q querier, user string, amount float64, now time.Time) error {
	if amount <= 0 {
		return nil
	}
	v, err := loadVitals(q, user, now)
	if err != nil || v.out || v.hp >= float64(v.max) {
		return err
	}
	return setHP(q, user, math.Min(float64(v.max), v.hp+amount), now)
}

// addEvent records a boss attack, rage or knockout. post: Evelyn says it in
// the channel.
func addEvent(q querier, kind, text string, post bool, at time.Time) error {
	return addEventShort(q, kind, text, "", post, at)
}

// addEventShort records an event with a short form for the page's feed
// (the full text is what Evelyn posts).
func addEventShort(q querier, kind, text, short string, post bool, at time.Time) error {
	_, err := q.Exec(`INSERT INTO events (kind, text, short, post, at) VALUES (?, ?, ?, ?, ?)`, kind, text, short, boolInt(post), at.Unix())
	return err
}

// target is a player a raid boss can hit: alive, and has hurt it.
type target struct {
	id, name string
	dmg      int64
}

func targets(tx *sql.Tx, raid int, now time.Time) ([]target, error) {
	rows, err := tx.Query(`SELECT r.user, u.name, r.dmg, u.out, u.hp_at FROM raid_dmg r JOIN users u ON u.id = r.user
		WHERE r.raid = ? AND r.dmg > 0 ORDER BY r.dmg DESC, r.user`, raid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []target
	for rows.Next() {
		var t target
		var ko bool
		var koAt int64
		if err := rows.Scan(&t.id, &t.name, &t.dmg, &ko, &koAt); err != nil {
			return nil, err
		}
		if !game.StillOut(ko, koAt, now.Unix()) {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

// bossAttack is raid boss idx hitting back as it drops to pct % HP: usually
// at everyone who has hurt it, but a variant boss sometimes flies into a
// rage at one of them instead.
func bossAttack(tx *sql.Tx, idx int, boss game.Boss, pct int, rng *rand.Rand, at time.Time) error {
	ts, err := targets(tx, idx, at)
	if err != nil || len(ts) == 0 {
		return err
	}
	dmg := float64(game.AttackDamage(idx, boss.Variant))
	if boss.CanRage() && rng.Float64() < game.RageChance {
		t := pickByDamage(rng, ts)
		if blocked, err := useShield(tx, t.id, at); err != nil || blocked {
			if err != nil {
				return err
			}
			return addEventShort(tx, "rage", fmt.Sprintf("💢 %s flies into a rage and goes for %s, but their Shield takes it.", boss.Name, t.name),
				fmt.Sprintf("💢 Rage at %s, blocked by a Shield", t.name), true, at)
		}
		v, err := loadVitals(tx, t.id, at)
		if err != nil {
			return err
		}
		// A rage always knocks its target out (15 Dec 2026, the user: it
		// makes the Shield worth having). It used to be 4x a normal attack.
		if err := setHP(tx, t.id, 0, at); err != nil {
			return err
		}
		text := fmt.Sprintf("💢 %s flies into a rage and goes for %s: %d damage. %s is out of the raid.", boss.Name, t.name, int(math.Ceil(v.hp)), t.name)
		return addEventShort(tx, "rage", text, fmt.Sprintf("💢 Rage: %s knocked out", t.name), true, at)
	}

	var downed, shielded, hit []string
	for _, t := range ts {
		if blocked, err := useShield(tx, t.id, at); err != nil {
			return err
		} else if blocked {
			shielded = append(shielded, t.name)
			continue
		}
		hit = append(hit, t.name)
		v, err := loadVitals(tx, t.id, at)
		if err != nil {
			return err
		}
		if err := setHP(tx, t.id, v.hp-dmg, at); err != nil {
			return err
		}
		if v.hp-dmg <= 0 {
			downed = append(downed, t.name)
		}
	}
	who := fmt.Sprintf("%d players", len(hit))
	if len(hit) == 1 {
		who = hit[0]
	}
	text := fmt.Sprintf("%s hits back at %d%%: %d damage to %s.", boss.Name, pct, int(dmg), who)
	short := fmt.Sprintf("%d%%: %d damage to %s", pct, int(dmg), who)
	if len(shielded) > 0 {
		text += fmt.Sprintf(" %s blocked it with a Shield.", andList(shielded))
		short += fmt.Sprintf(" (%s blocked)", andList(shielded))
		if len(hit) == 0 {
			text = fmt.Sprintf("%s hits back at %d%%, but %s blocked it with a Shield.", boss.Name, pct, andList(shielded))
			short = fmt.Sprintf("%d%%: %s blocked it", pct, andList(shielded))
		}
	}
	if err := addEventShort(tx, "attack", text, short, false, at); err != nil {
		return err
	}
	if len(downed) == 0 {
		return nil
	}
	verb := knockVerbs[rng.IntN(len(knockVerbs))]
	return addEventShort(tx, "knockout", fmt.Sprintf("☠️ %s %s %s.", boss.Name, verb, andList(downed)),
		fmt.Sprintf("☠️ %s knocked out", andList(downed)), true, at)
}

// knockVerbs vary Evelyn's knockout lines.
var knockVerbs = []string{"knocks out", "flattens", "lays out", "sends home", "deletes", "puts down"}

// pickByDamage picks a player, likelier the more damage they've done.
func pickByDamage(rng *rand.Rand, ts []target) target {
	var total int64
	for _, t := range ts {
		total += t.dmg
	}
	n := rng.Int64N(total)
	for _, t := range ts {
		if n < t.dmg {
			return t
		}
		n -= t.dmg
	}
	return ts[len(ts)-1]
}

// andList is "a", "a and b", "a, b and c".
func andList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// reviveAll brings back everyone a raid boss knocked out, at full HP, once
// it dies.
func reviveAll(tx *sql.Tx, at time.Time) error {
	_, err := tx.Exec(`UPDATE users SET out = 0, hp = -1, hp_at = ? WHERE out = 1`, at.Unix())
	return err
}

// useMedkit restores half the player's HP, or gets a knocked-out player back
// up at full HP.
func useMedkit(tx querier, user string, it StoredItem, now time.Time) (string, error) {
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
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	if v.out {
		return fmt.Sprintf("Back on your feet at full health (%d HP). Your messages hit the raid boss again.", v.max), nil
	}
	return fmt.Sprintf("Patched up: back to full health (%d HP).", v.max), nil
}

// Buy buys a thing from the shop with slopcoin.
func (s *Store) Buy(user, thing string, now time.Time) (string, error) {
	price := game.Price(thing)
	if price == 0 {
		return "", refuse("The shop doesn't sell that.")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var coins int64
	if err := tx.QueryRow(`SELECT slopcoin FROM users WHERE id = ?`, user).Scan(&coins); err != nil {
		return "", err
	}
	name := game.Things[thing].Name
	if coins < price {
		return "", refuse("A %s costs %d slopcoin; you have %d.", name, price, coins)
	}
	if _, err := tx.Exec(`UPDATE users SET slopcoin = slopcoin - ? WHERE id = ?`, price, user); err != nil {
		return "", err
	}
	if _, err := addItem(tx, user, game.Item{Kind: game.Things[thing].Kind, Thing: thing}, "the shop", now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Bought a %s for %d slopcoin (%d left).", name, price, coins-price), nil
}

// News is the events Evelyn should post, after event id `after`.
func (s *Store) News(after int64) ([]EventView, error) {
	return s.events(`WHERE post = 1 AND id > ? ORDER BY id LIMIT 20`, after)
}

// EventView is a boss attack, rage or knockout.
type EventView struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Short string `json:"short,omitempty"` // the page's feed line, if it has one
	At    int64  `json:"at"`
}

func (s *Store) events(tail string, args ...any) ([]EventView, error) {
	rows, err := s.db.Query(`SELECT id, kind, text, short, at FROM events `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventView{}
	for rows.Next() {
		var e EventView
		if err := rows.Scan(&e.ID, &e.Kind, &e.Text, &e.Short, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
