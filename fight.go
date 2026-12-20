package main

import (
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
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
	// ...and lets go of the adrenaline they held.
	if _, err := q.Exec(`DELETE FROM reserves WHERE user = ?`, user); err != nil {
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

// isQuiet says whether a player is left out of Discord posts: a bot, or
// someone on autopilot who has never opened the page (16 Dec 2026, the
// user: they're only mentioned for Mythic+ raid loot). "" is quiet.
func isQuiet(q querier, user string) (bool, error) {
	if user == "" {
		return true, nil
	}
	var bot, joined bool
	err := q.QueryRow(`SELECT bot, joined FROM users WHERE id = ?`, user).Scan(&bot, &joined)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return bot || !joined, err
}

// target is a player a raid boss can hit: alive, and has hurt it.
type target struct {
	id, name string
	dmg      int64
	quiet    bool // not named in Discord (isQuiet)
}

func targets(tx *sql.Tx, raid int, now time.Time) ([]target, error) {
	rows, err := tx.Query(`SELECT r.user, u.name, r.dmg, u.out, u.hp_at, u.bot OR NOT u.joined FROM raid_dmg r JOIN users u ON u.id = r.user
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
		if err := rows.Scan(&t.id, &t.name, &t.dmg, &ko, &koAt, &t.quiet); err != nil {
			return nil, err
		}
		if !game.StillOut(ko, koAt, now.Unix()) {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

// bossAttack is raid boss idx hitting back at threshold step (as it drops
// to game.StepPct(step) % HP): usually at everyone who has hurt it, a share
// of each one's own max HP, but a variant boss sometimes flies into a rage
// at one of them instead.
func bossAttack(tx *sql.Tx, idx int, boss game.Boss, step int, rng *rand.Rand, at time.Time) error {
	pct := game.StepPct(step)
	ts, err := targets(tx, idx, at)
	if err != nil || len(ts) == 0 {
		return err
	}
	// Taunt: while anyone has one running, attacks and rages land on them
	// alone, and attacks take half as much (Season 3, R12: taking nine
	// attacks alone just knocked you out). A rage still knocks out.
	var taunters []target
	for _, t := range ts {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM effects WHERE user = ? AND kind = ? AND until > ?`, t.id, game.EffectTaunt, at.Unix()).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			taunters = append(taunters, t)
		}
	}
	share := game.MutatedSweep(game.SweepShare(step, boss.Variant, sweepKills(idx)), boss.Mutator)
	if len(taunters) > 0 {
		ts = taunters
		share *= game.TauntShare
	}
	if boss.CanRage() && rng.Float64() < game.RageChance {
		t := pickByDamage(rng, ts)
		if blocked, err := useShield(tx, t.id, at); err != nil || blocked {
			if err != nil {
				return err
			}
			return addEventShort(tx, "rage", fmt.Sprintf("💢 %s flies into a rage and goes for %s, but their Shield takes it.", boss.Name, t.name),
				fmt.Sprintf("💢 Rage at %s, blocked by a Shield", t.name), !t.quiet, at)
		}
		v, err := loadVitals(tx, t.id, at)
		if err != nil {
			return err
		}
		if err := raidStat(tx, idx, t.id, `sweeps = sweeps + 1`); err != nil { // Punching Bag (M2)
			return err
		}
		// A rage always knocks its target out (15 Dec 2026, the user: it
		// makes the Shield worth having). It used to be 4x a normal attack.
		if held, err := secondWind(tx, t.id, at); err != nil || held {
			if err != nil {
				return err
			}
			return addEventShort(tx, "rage", fmt.Sprintf("💢 %s flies into a rage and goes for %s, who holds on with a Second Wind.", boss.Name, t.name),
				fmt.Sprintf("💢 Rage at %s, held on (Second Wind)", t.name), !t.quiet, at)
		}
		if err := setHP(tx, t.id, 0, at); err != nil {
			return err
		}
		text := fmt.Sprintf("💢 %s flies into a rage and goes for %s: %d damage. %s is out of the raid.%s", boss.Name, t.name, int(math.Ceil(v.hp)), t.name, taunt(boss, idx, step))
		return addEventShort(tx, "rage", text, fmt.Sprintf("💢 Rage: %s knocked out", t.name), !t.quiet, at)
	}

	var downed, loudDowned, shielded, hit, held []string
	for _, t := range ts {
		if blocked, err := useShield(tx, t.id, at); err != nil {
			return err
		} else if blocked {
			shielded = append(shielded, t.name)
			// Thorns still hit back when a Shield takes the sweep (16 Dec 2026, the user).
			if err := thorns(tx, t.id, idx, at, boss.Mutator); err != nil {
				return err
			}
			continue
		}
		hit = append(hit, t.name)
		if err := raidStat(tx, idx, t.id, `sweeps = sweeps + 1`); err != nil { // Punching Bag (M2)
			return err
		}
		v, err := loadVitals(tx, t.id, at)
		if err != nil {
			return err
		}
		dmg := share * float64(v.max)
		if err := thorns(tx, t.id, idx, at, boss.Mutator); err != nil {
			return err
		}
		if v.hp-dmg <= 0 {
			if ok, err := secondWind(tx, t.id, at); err != nil {
				return err
			} else if ok {
				held = append(held, t.name)
				continue
			}
		}
		if err := setHP(tx, t.id, v.hp-dmg, at); err != nil {
			return err
		}
		if v.hp-dmg <= 0 {
			downed = append(downed, t.name)
			if !t.quiet {
				loudDowned = append(loudDowned, t.name)
			}
		}
	}
	who := fmt.Sprintf("%d players", len(hit))
	if len(hit) == 1 {
		who = hit[0]
	}
	sp := int(math.Round(share * 100))
	text := fmt.Sprintf("%s hits back at %d%%: %d%% of the HP of %s.%s", boss.Name, pct, sp, who, taunt(boss, idx, step))
	short := fmt.Sprintf("%d%%: %d%% HP off %s", pct, sp, who)
	if len(shielded) > 0 {
		text += fmt.Sprintf(" %s blocked it with a Shield.", andList(shielded))
		short += fmt.Sprintf(" (%s blocked)", andList(shielded))
		if len(hit) == 0 {
			text = fmt.Sprintf("%s hits back at %d%%, but %s blocked it with a Shield.", boss.Name, pct, andList(shielded))
			short = fmt.Sprintf("%d%%: %s blocked it", pct, andList(shielded))
		}
	}
	if len(held) > 0 {
		short += fmt.Sprintf(" (%s held on)", andList(held))
		text += fmt.Sprintf(" %s held on with a Second Wind.", andList(held))
	}
	if err := addEventShort(tx, "attack", text, short, false, at); err != nil {
		return err
	}
	if len(downed) == 0 {
		return nil
	}
	// Discord hears only about people (no bots, nobody on autopilot); the
	// page's feed lists everyone.
	// Her own knockout verbs (Season 3, U6), else the generic ones; the
	// same one roll as before either way.
	verb := rng.IntN(len(knockVerbs))
	named := loudDowned
	if len(named) == 0 { // not posted, so the page's own copy names them
		named = downed
	}
	return addEventShort(tx, "knockout", fmt.Sprintf("☠️ %s %s.%s", boss.Name, boss.Look.KnockLine(verb, knockVerbs, andList(named)), taunt(boss, idx, step)),
		fmt.Sprintf("☠️ %s knocked out", andList(downed)), false && len(loudDowned) > 0, at) // not posted for now (18 Dec 2026, the user)
}

// secondWind spends a player's Second Wind, if they have one ready, leaving
// them on game.SecondWindHP; it says whether it did.
func secondWind(tx *sql.Tx, user string, at time.Time) (bool, error) {
	lo, _, err := loadout(tx, user)
	if err != nil || !lo.SecondWind {
		return false, err
	}
	res, err := tx.Exec(`UPDATE users SET second_wind = 1 WHERE id = ? AND second_wind = 0`, user)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	return true, setHP(tx, user, game.SecondWindHP, at)
}

// thorns queues a player's Thorns hit back at the raid boss: game.ThornsChars
// characters of plain damage a Thorns power-up. It lands at once, through
// the poison queue (a hit can't start inside the attack that caused it).
func thorns(tx *sql.Tx, user string, idx int, at time.Time, mut game.Mutator) error {
	lo, _, err := loadout(tx, user)
	if err != nil || lo.Thorns == 0 || mut == game.Arena { // a power-up: nothing in Arena
		return err
	}
	d, _ := game.Damage(game.Msg{Chars: game.ThornsChars * lo.Thorns}, lo, 1, 1, 1)
	h := fnv.New64a()
	h.Write([]byte("thorns:" + user))
	_, err = tx.Exec(`INSERT INTO poison (user, raid, ladder, due, kind, seed, raid_idx) VALUES (?, ?, ?, ?, 'thorns', ?, ?)`,
		user, d, d, at.Unix(), tickSeed(h.Sum64(), uint64(at.UnixNano())), idx)
	return err
}

// taunt is what the boss says as she hits back at a step, quoted after a
// space (Season 3, U6), or "" if the roster gives her no lines. It's picked
// from the raid and step rather than the fight's random numbers, so adding
// lines changes no roll; the page shows it in a speech bubble.
func taunt(b game.Boss, idx, step int) string {
	h := fnv.New64a()
	fmt.Fprintf(h, "taunt:%d:%d", idx, step)
	if l := b.Look.Line(h.Sum64()); l != "" {
		return fmt.Sprintf(" \"%s\"", l)
	}
	return ""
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

// reviveAll, when a raid boss dies, puts everyone back at full HP: the
// knocked out and the merely hurt alike (17 Dec 2026, the user: raids died
// faster than regen, so people went into the next one nearly empty).
func reviveAll(tx *sql.Tx, at time.Time) error {
	_, err := tx.Exec(`UPDATE users SET out = 0, hp = -1, hp_at = ? WHERE out = 1 OR hp >= 0`, at.Unix())
	return err
}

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
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	if v.out {
		return fmt.Sprintf("Back on your feet at full health (%d HP). Your messages hit the raid boss again.", v.max), nil
	}
	return fmt.Sprintf("Patched up: back to full health (%d HP).", v.max), nil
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
	if err := addEventShort(tx, "revive", text, fmt.Sprintf("🩹 %s revived %s", me, name), !quiet, now); err != nil {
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

// Buy buys a thing from the shop with slopcoin.
func (s *Store) Buy(user, thing string, now time.Time) (string, error) {
	price := game.Price(thing)
	day := dealDay(now)
	deal := false
	if d, p := game.DailyDeal(day); price == 0 && thing == d {
		price, deal = p, true
	}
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
		return "", refuse("A %s costs %s slopcoin; you have %s.", name, commas(price), commas(coins))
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
	if err := ledger(tx, user, now, "coins:spent", price, "buy:"+thing, 1); err != nil {
		return "", err
	}
	if _, err := addItem(tx, user, game.Item{Kind: game.Things[thing].Kind, Thing: thing}, "the shop", now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Bought a %s for %s slopcoin (%s left).", name, commas(price), commas(coins-price)), nil
}

// dealDay is the day a daily deal is for: the UTC date.
func dealDay(now time.Time) string { return now.UTC().Format("2006-01-02") }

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
