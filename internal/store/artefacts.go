package store

import (
	"fmt"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// activate uses an artefact: it holds its cost of the adrenaline bar while
// it runs (18 Dec 2026; it used to spend adrenaline chat had filled). The
// same effect again adds its time; different effects run side by side.
func activate(tx querier, user string, it StoredItem, now time.Time) (string, error) {
	art := game.Things[it.Thing]
	p, err := loadPlayer(tx, user)
	if err != nil {
		return "", err
	}
	weapon, err := wornWeapon(tx, user)
	if err != nil {
		return "", err
	}
	g, err := gridOf(tx, user)
	if err != nil {
		return "", err
	}
	cost := g.ArtefactCost(art.Cost)
	each, most := g.ArtefactSecs()
	limit := game.AdrenalineCap(game.LoadoutOf(weapon).WithGrid(g))
	// Holds that have ended go (B7: they were only cleared by a knockout).
	if _, err := tx.Exec(`DELETE FROM reserves WHERE user = ? AND until <= ?`, user, now.Unix()); err != nil {
		return "", err
	}
	free, err := freeAdrenaline(tx, user, limit, now)
	if err != nil {
		return "", err
	}
	if free < float64(cost) {
		if float64(cost) > limit {
			return "", refuse("%s needs %d adrenaline and your bar only holds %d. Energy makes it bigger.", art.Name, cost, int(limit))
		}
		return "", refuse("%s needs %d adrenaline and you have %d free. Your running artefacts hold the rest until they end.", art.Name, cost, int(free))
	}
	// How long it runs from now: the same effect again adds to what's left.
	fx, err := effects(tx, user, now)
	if err != nil {
		return "", err
	}
	mins := (min(max(fx[art.Effect]-now.Unix(), 0)+each, most) + 59) / 60
	var msg string
	switch art.Effect {
	case game.EffectDamage:
		// A weaker damage artefact can't replace a stronger one still running.
		cur := p.boostAt(now)
		if cur > art.Boost {
			return "", refuse("Your %d× damage is still running for %d more minutes; %s would weaken it.",
				cur, (p.boostUntil-now.Unix()+59)/60, art.Name)
		}
		until := now.Unix() + each
		if cur == art.Boost && art.Boost > 1 {
			// The same again adds its hour, up to two (16 Dec 2026, review 3).
			until = min(p.boostUntil+each, now.Unix()+most)
		}
		if _, err := tx.Exec(`UPDATE users SET boost = ?, boost_until = ? WHERE id = ?`, art.Boost, until, user); err != nil {
			return "", err
		}
		msg = fmt.Sprintf("Your messages do %d× damage for the next %d minutes.", art.Boost, (until-now.Unix()+59)/60)
	case game.EffectRegen:
		v, err := loadVitals(tx, user, now)
		if err != nil {
			return "", err
		}
		if v.out {
			return "", refuse("You're knocked out: a Booster can't get you up, a Medkit can.")
		}
		if err := setHP(tx, user, float64(v.max), now); err != nil {
			return "", err
		}
		msg = fmt.Sprintf("Back to full HP, and healing %d× as fast for the next %d minutes.", game.RegenMult, mins)
	case game.EffectShield:
		msg = fmt.Sprintf("Raid boss attacks and rages on you are blocked for the next %d minutes.", mins)
	case game.EffectLuck:
		msg = fmt.Sprintf("%d× the chance to find things for the next %d minutes.", game.CharmMult, mins)
	case game.EffectVenom:
		msg = fmt.Sprintf("%d× poison for the next %d minutes.", game.VenomMult, mins)
	case game.EffectVorpal:
		msg = fmt.Sprintf("+%g%% Vorpal chance a message for the next %d minutes.", game.VorpalEdgeChance*100, mins)
	case game.EffectMidas:
		msg = fmt.Sprintf("1 slopcoin for every character for the next %d minutes.", mins)
		if game.MidasCharsPerCoin > 1 {
			msg = fmt.Sprintf("1 slopcoin for every %d characters for the next %d minutes.", game.MidasCharsPerCoin, mins)
		}
	case game.EffectEcho:
		msg = fmt.Sprintf("Your messages can echo for the next %d minutes.", mins)
	case game.EffectFocus:
		msg = fmt.Sprintf("%d× your crit chance for the next %d minutes.", game.FocusMult, mins)
	case game.EffectDeadeye:
		msg = fmt.Sprintf("Every message crits, with +%d%% crit damage, for the next %d minutes.", game.DeadeyeCritDmg, mins)
	case game.EffectAnalyse:
		msg = fmt.Sprintf("Every boss is weak to poison, crits, echoes and Vorpal for the next %d minutes.", mins)
	case game.EffectTaunt:
		msg = fmt.Sprintf("For the next %d minutes you take every raid attack and rage for everyone. Attacks hit you half as hard.", mins)
	case game.EffectScavenge:
		msg = fmt.Sprintf("Your own boss kills drop an extra for the next %d minutes.", mins)
	case game.EffectHourglass:
		n, err := lengthenAll(tx, user, now)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", refuse("You have no artefacts running for the Hourglass to lengthen.")
		}
		msg = fmt.Sprintf("%d more minutes for your %d running artefact%s.", game.HourglassSeconds/60, n, plural(n))
	default:
		return "", refuse("Nothing happens.")
	}
	if art.Effect != game.EffectDamage && art.Effect != game.EffectHourglass {
		if err := startEffect(tx, user, art.Effect, now); err != nil {
			return "", err
		}
	}
	// Hold its cost until it ends: the effect's end, the boost's, or for an
	// Hourglass the latest thing it lengthened.
	var until int64
	var q string
	switch art.Effect {
	case game.EffectDamage:
		q = `SELECT boost_until FROM users WHERE id = ?`
	case game.EffectHourglass:
		q = `SELECT MAX(until) FROM reserves WHERE user = ?`
	default:
		q = `SELECT until FROM effects WHERE user = ? AND kind = '` + string(art.Effect) + `'`
	}
	if err := tx.QueryRow(q, user).Scan(&until); err != nil {
		return "", err
	}
	if err := reserve(tx, user, string(art.Effect), cost, until); err != nil {
		return "", err
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	if err := jobDone(tx, user, game.JobArtefacts, 1, now); err != nil { // a daily job (M6)
		return "", err
	}
	if err := ledger(tx, user, now, "artefacts", 1); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s! %s", art.Name, msg), nil
}

// lengthenAll adds the Hourglass's time to every artefact a player has
// running, the damage boost included, and says how many.
func lengthenAll(tx querier, user string, now time.Time) (int, error) {
	res, err := tx.Exec(`UPDATE effects SET until = until + ? WHERE user = ? AND until > ?`, game.HourglassSeconds, user, now.Unix())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	res, err = tx.Exec(`UPDATE users SET boost_until = boost_until + ? WHERE id = ? AND boost > 1 AND boost_until > ?`, game.HourglassSeconds, user, now.Unix())
	if err != nil {
		return 0, err
	}
	m, _ := res.RowsAffected()
	// What they hold of the adrenaline bar runs on with them.
	if _, err := tx.Exec(`UPDATE reserves SET until = until + ? WHERE user = ? AND until > ?`, game.HourglassSeconds, user, now.Unix()); err != nil {
		return 0, err
	}
	return int(n + m), nil
}
