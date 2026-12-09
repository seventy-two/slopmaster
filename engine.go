package main

import (
	"database/sql"
	"encoding/json"
	"math/rand/v2"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// rngSalt is mixed into each message's seed: a message always rolls the same.
const rngSalt = 0x5105_3a57e2

// Drop is one item a kill gave someone, for the kill feed and Evelyn's post.
// The rarity's name and colour, and whether it's rare enough to announce,
// are filled in when kills are read.
type Drop struct {
	Name       string      `json:"name"`
	Item       string      `json:"item"`
	Rarity     game.Rarity `json:"rarity"`
	Slot       game.Slot   `json:"slot"`
	RarityName string      `json:"rarity_name,omitempty"`
	Color      string      `json:"color,omitempty"`
	Notable    bool        `json:"notable,omitempty"`
}

// TopHit is one player's damage on a boss.
type TopHit struct {
	Name string `json:"name"`
	Dmg  int64  `json:"dmg"`
}

// Apply deals the hits and saves the cursor with them, all in one
// transaction, so a crash never loses or repeats damage.
func (s *Store) Apply(hits []Hit, cur Cursor) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, h := range hits {
		if err := applyHit(tx, h); err != nil {
			return err
		}
	}
	if err := setCursor(tx, cur); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM hits WHERE id <= (SELECT MAX(id) FROM hits) - ?`, keepHits); err != nil {
		return err
	}
	return tx.Commit()
}

func applyHit(tx *sql.Tx, h Hit) error {
	if err := touchUser(tx, h.UserID, h.Name); err != nil {
		return err
	}
	var ladder int
	var ladderDmg int64
	if err := tx.QueryRow(`SELECT ladder, ladder_dmg FROM users WHERE id = ?`, h.UserID).Scan(&ladder, &ladderDmg); err != nil {
		return err
	}
	worn, err := gear(tx, h.UserID)
	if err != nil {
		return err
	}
	raidIdx, raidDmg, err := currentRaid(tx)
	if err != nil {
		return err
	}

	rng := rand.New(rand.NewPCG(h.MsgID, rngSalt))
	critRoll := rng.Float64()
	m := game.Msg{Chars: h.Chars, Reply: h.Reply}
	rd, crit := game.Damage(m, worn, game.Raid(raidIdx).Weak, critRoll)
	ld, _ := game.Damage(m, worn, game.Ladder(ladder).Weak, critRoll)

	// The raid: damage past a kill carries on to the next boss.
	for left := rd; left > 0; {
		boss := game.Raid(raidIdx)
		dealt := min(left, boss.HP-raidDmg)
		if _, err := tx.Exec(`INSERT INTO raid_dmg (raid, user, dmg) VALUES (?, ?, ?)
			ON CONFLICT(raid, user) DO UPDATE SET dmg = dmg + excluded.dmg`, raidIdx, h.UserID, dealt); err != nil {
			return err
		}
		raidDmg += dealt
		left -= dealt
		if raidDmg < boss.HP {
			if _, err := tx.Exec(`UPDATE raids SET dmg = ? WHERE idx = ?`, raidDmg, raidIdx); err != nil {
				return err
			}
			break
		}
		if err := killRaid(tx, raidIdx, boss, rng, h.At); err != nil {
			return err
		}
		raidIdx, raidDmg = raidIdx+1, 0
	}

	// The player's own ladder, likewise.
	for left := ld; left > 0; {
		boss := game.Ladder(ladder)
		dealt := min(left, boss.HP-ladderDmg)
		ladderDmg += dealt
		left -= dealt
		if ladderDmg < boss.HP {
			break
		}
		if err := killLadder(tx, h.UserID, h.Name, ladder, boss, rng, h.At); err != nil {
			return err
		}
		ladder, ladderDmg = ladder+1, 0
	}
	if _, err := tx.Exec(`UPDATE users SET ladder = ?, ladder_dmg = ?, dealt = dealt + ?, messages = messages + 1, crits = crits + ? WHERE id = ?`,
		ladder, ladderDmg, ld, boolInt(crit), h.UserID); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO hits (user, name, raid, ladder, crit, at) VALUES (?, ?, ?, ?, ?, ?)`,
		h.UserID, h.Name, rd, ld, boolInt(crit), h.At.Unix())
	return err
}

func currentRaid(q querier) (int, int64, error) {
	var idx int
	var dmg int64
	err := q.QueryRow(`SELECT idx, dmg FROM raids WHERE ended IS NULL ORDER BY idx DESC LIMIT 1`).Scan(&idx, &dmg)
	return idx, dmg, err
}

// killRaid ends raid idx: everyone who hit it rolls loot by their share of
// the damage, and the next boss arrives.
func killRaid(tx *sql.Tx, idx int, boss game.Boss, rng *rand.Rand, at time.Time) error {
	rows, err := tx.Query(`SELECT r.user, u.name, r.dmg FROM raid_dmg r JOIN users u ON u.id = r.user
		WHERE r.raid = ? ORDER BY r.dmg DESC, r.user`, idx)
	if err != nil {
		return err
	}
	type hitter struct {
		id, name string
		dmg      int64
	}
	var hitters []hitter
	var total int64
	for rows.Next() {
		var h hitter
		if err := rows.Scan(&h.id, &h.name, &h.dmg); err != nil {
			rows.Close()
			return err
		}
		hitters = append(hitters, h)
		total += h.dmg
	}
	rows.Close()

	var top []TopHit
	var drops []Drop
	for i, h := range hitters {
		if i < 3 {
			top = append(top, TopHit{h.name, h.dmg})
		}
		for _, it := range game.RaidLoot(rng, float64(h.dmg)/float64(total)) {
			if _, err := addItem(tx, h.id, it, boss.Name, at); err != nil {
				return err
			}
			drops = append(drops, Drop{Name: h.name, Item: it.Name, Rarity: it.Rarity, Slot: it.Slot})
		}
	}
	if _, err := tx.Exec(`UPDATE raids SET dmg = ?, ended = ? WHERE idx = ?`, boss.HP, at.Unix(), idx); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO raids (idx, started) VALUES (?, ?)`, idx+1, at.Unix()); err != nil {
		return err
	}
	return addKill(tx, "raid", idx, boss.Name, "", top, drops, true, at)
}

// killLadder moves a player past ladder boss n with its loot. Only a very
// rare drop (game.Announce or better) is announced in Discord.
func killLadder(tx *sql.Tx, user, name string, n int, boss game.Boss, rng *rand.Rand, at time.Time) error {
	var drops []Drop
	announce := false
	for _, it := range game.LadderLoot(rng, n) {
		if _, err := addItem(tx, user, it, boss.Name, at); err != nil {
			return err
		}
		drops = append(drops, Drop{Name: name, Item: it.Name, Rarity: it.Rarity, Slot: it.Slot})
		if it.Rarity.Notable() {
			announce = true
		}
	}
	return addKill(tx, "ladder", n, boss.Name, user, []TopHit{{name, boss.HP}}, drops, announce, at)
}

func addKill(tx *sql.Tx, kind string, idx int, boss, user string, top []TopHit, drops []Drop, announce bool, at time.Time) error {
	if top == nil {
		top = []TopHit{}
	}
	if drops == nil {
		drops = []Drop{}
	}
	t, _ := json.Marshal(top)
	d, _ := json.Marshal(drops)
	var u any
	if user != "" {
		u = user
	}
	_, err := tx.Exec(`INSERT INTO kills (kind, boss_idx, boss, user, top, drops, announce, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		kind, idx, boss, u, string(t), string(d), boolInt(announce), at.Unix())
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
