package main

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/seventy-two/slopmaster/game"
)

// BossView is a boss and how hurt it is.
type BossView struct {
	Idx      int           `json:"idx"`
	Name     string        `json:"name"`
	HP       int64         `json:"hp"`
	Dmg      int64         `json:"dmg"`
	Weak     game.Weakness `json:"weak"`
	WeakText string        `json:"weak_text"`
}

func bossView(idx int, b game.Boss, dmg int64) BossView {
	return BossView{idx, b.Name, b.HP, dmg, b.Weak, b.Weak.Describe()}
}

// ItemView is an item with its affixes in words.
type ItemView struct {
	game.Item
	RarityName string   `json:"rarity_name"`
	Lines      []string `json:"lines"`
	Equipped   bool     `json:"equipped"`
	Source     string   `json:"source"`
}

// MeView is the logged-in player.
type MeView struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Boss     BossView   `json:"boss"`
	Dealt    int64      `json:"dealt"`
	Messages int64      `json:"messages"`
	Crits    int64      `json:"crits"`
	Items    []ItemView `json:"items"`
}

// HitView is one message's damage, for the feed and the hit effects.
type HitView struct {
	ID     int64  `json:"id"`
	User   string `json:"user"`
	Name   string `json:"name"`
	Raid   int64  `json:"raid"`
	Ladder int64  `json:"ladder"`
	Crit   bool   `json:"crit"`
	At     int64  `json:"at"`
}

// KillView is a boss kill and what it dropped.
type KillView struct {
	ID      int64    `json:"id"`
	Kind    string   `json:"kind"`
	BossIdx int      `json:"boss_idx"`
	Boss    string   `json:"boss"`
	User    string   `json:"user,omitempty"`
	Top     []TopHit `json:"top"`
	Drops   []Drop   `json:"drops"`
	At      int64    `json:"at"`
}

// State is everything the page shows.
type State struct {
	Raid    BossView   `json:"raid"`
	RaidTop []TopHit   `json:"raid_top"`
	Me      *MeView    `json:"me"`
	Hits    []HitView  `json:"hits"`
	Kills   []KillView `json:"kills"`
}

// State reads the game for the page; user is the logged-in player or "".
func (s *Store) State(user string) (*State, error) {
	st := &State{RaidTop: []TopHit{}, Hits: []HitView{}, Kills: []KillView{}}
	idx, dmg, err := currentRaid(s.db)
	if err != nil {
		return nil, err
	}
	st.Raid = bossView(idx, game.Raid(idx), dmg)

	rows, err := s.db.Query(`SELECT u.name, r.dmg FROM raid_dmg r JOIN users u ON u.id = r.user
		WHERE r.raid = ? ORDER BY r.dmg DESC, u.name LIMIT 10`, idx)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t TopHit
		if err := rows.Scan(&t.Name, &t.Dmg); err != nil {
			rows.Close()
			return nil, err
		}
		st.RaidTop = append(st.RaidTop, t)
	}
	rows.Close()

	rows, err = s.db.Query(`SELECT id, user, name, raid, ladder, crit, at FROM hits ORDER BY id DESC LIMIT 30`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var h HitView
		if err := rows.Scan(&h.ID, &h.User, &h.Name, &h.Raid, &h.Ladder, &h.Crit, &h.At); err != nil {
			rows.Close()
			return nil, err
		}
		st.Hits = append(st.Hits, h)
	}
	rows.Close()

	if st.Kills, err = s.kills(`ORDER BY k.id DESC LIMIT 15`); err != nil {
		return nil, err
	}
	if user != "" {
		if st.Me, err = s.me(user); err != nil {
			return nil, err
		}
	}
	return st, nil
}

func (s *Store) me(user string) (*MeView, error) {
	m := &MeView{ID: user, Items: []ItemView{}}
	var ladder int
	var ladderDmg int64
	err := s.db.QueryRow(`SELECT name, ladder, ladder_dmg, dealt, messages, crits FROM users WHERE id = ?`, user).
		Scan(&m.Name, &ladder, &ladderDmg, &m.Dealt, &m.Messages, &m.Crits)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m.Boss = bossView(ladder, game.Ladder(ladder), ladderDmg)

	rows, err := s.db.Query(`SELECT id, slot, rarity, name, affixes, equipped, source FROM items
		WHERE user = ? ORDER BY equipped DESC, id DESC LIMIT 200`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it ItemView
		var affixes string
		if err := rows.Scan(&it.ID, &it.Slot, &it.Rarity, &it.Name, &affixes, &it.Equipped, &it.Source); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(affixes), &it.Affixes); err != nil {
			return nil, err
		}
		it.RarityName = it.Rarity.String()
		it.Lines = []string{}
		for _, a := range it.Affixes {
			it.Lines = append(it.Lines, a.Describe())
		}
		if it.Slot == game.Pet {
			it.Lines = append(it.Lines, "Cosmetic")
		}
		m.Items = append(m.Items, it)
	}
	return m, rows.Err()
}

// Announcements are the kills Evelyn should post, after kill id `after`.
func (s *Store) Announcements(after int64) ([]KillView, error) {
	return s.kills(`WHERE k.announce = 1 AND k.id > ? ORDER BY k.id LIMIT 20`, after)
}

func (s *Store) kills(tail string, args ...any) ([]KillView, error) {
	rows, err := s.db.Query(`SELECT k.id, k.kind, k.boss_idx, k.boss, COALESCE(u.name, ''), k.top, k.drops, k.at
		FROM kills k LEFT JOIN users u ON u.id = k.user `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KillView{}
	for rows.Next() {
		var k KillView
		var top, drops string
		if err := rows.Scan(&k.ID, &k.Kind, &k.BossIdx, &k.Boss, &k.User, &top, &drops, &k.At); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(top), &k.Top); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(drops), &k.Drops); err != nil {
			return nil, err
		}
		for i := range k.Drops {
			d := &k.Drops[i]
			d.RarityName, d.Color, d.Notable = d.Rarity.String(), d.Rarity.Color(), d.Rarity.Notable()
		}
		out = append(out, k)
	}
	return out, rows.Err()
}
