package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// kill is a boss kill to record. Next is the raid boss that came after a
// raid kill (-1 for none).
type kill struct {
	kind        string
	idx         int
	boss, user  string
	top         []TopHit
	drops       []Drop
	announce    bool
	nextIdx     int
	nextVariant game.Variant
	finisher    string // raid kills: who landed the killing blow ("" to leave unnamed)
	awards      []Award
	outcome     game.RaidOutcome // raid kills: killed, wounded or got away (R2)
	done        float64          // raid kills: the share of it players took off
}

func addKill(tx *sql.Tx, k kill, at time.Time) error {
	if k.top == nil {
		k.top = []TopHit{}
	}
	if k.drops == nil {
		k.drops = []Drop{}
	}
	if k.awards == nil {
		k.awards = []Award{}
	}
	t, _ := json.Marshal(k.top)
	d, _ := json.Marshal(k.drops)
	aw, _ := json.Marshal(k.awards)
	var u any
	if k.user != "" {
		u = k.user
	}
	_, err := tx.Exec(`INSERT INTO kills (kind, boss_idx, boss, user, top, drops, announce, next_idx, next_variant, finisher, awards, outcome, done, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.kind, k.idx, k.boss, u, string(t), string(d), boolInt(k.announce), k.nextIdx, k.nextVariant, k.finisher, string(aw), k.outcome, k.done, at.Unix())
	return err
}

// KillView is a boss kill and what it dropped.
type KillView struct {
	ID      int64     `json:"id"`
	Kind    string    `json:"kind"`
	BossIdx int       `json:"boss_idx"`
	Boss    string    `json:"boss"`
	User    string    `json:"user,omitempty"`
	Top     []TopHit  `json:"top"`
	Drops   []Drop    `json:"drops"`
	Next    *BossView `json:"next,omitempty"` // raid kills: the boss that came next
	// Finisher landed a raid kill's killing blow (an extra drop); "" for a
	// bot or someone on autopilot.
	Finisher string `json:"finisher,omitempty"`
	// Awards are a raid kill's named awards (M2), an extra drop each.
	Awards []Award `json:"awards,omitempty"`
	// Outcome is how a raid boss ended (R2): "killed", "wounded" (it got
	// away with 30-60% done) or "escaped" (under 30%); "" for ladder kills
	// and raid kills from before Season 3. Done is the share players did.
	Outcome game.RaidOutcome `json:"outcome,omitempty"`
	Done    float64          `json:"done,omitempty"`
	At      int64            `json:"at"`
}

// RaidNow is the raid boss up now, for Evelyn's intro post.
func (s *Store) RaidNow() (BossView, error) {
	idx, dmg, b, err := currentRaid(s.db)
	if err != nil {
		return BossView{}, err
	}
	return bossView(idx, b, dmg), nil
}

// Announcements are the kills Evelyn should post, after kill id `after`.
func (s *Store) Announcements(after int64) ([]KillView, error) {
	return s.kills(`WHERE k.announce = 1 AND k.id > ? ORDER BY k.id LIMIT 20`, after)
}

func (s *Store) kills(tail string, args ...any) ([]KillView, error) {
	rows, err := s.db.Query(`SELECT k.id, k.kind, k.boss_idx, k.boss, COALESCE(u.name, ''), k.top, k.drops,
		k.next_idx, k.next_variant, COALESCE(r.power, 1), COALESCE(r.mutator, ''), k.finisher, k.awards, k.outcome, k.done, k.at
		FROM kills k LEFT JOIN users u ON u.id = k.user LEFT JOIN raids r ON r.idx = k.next_idx `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KillView{}
	for rows.Next() {
		var k KillView
		var top, drops, awards string
		var nextIdx int
		var nextVariant game.Variant
		var nextPower float64
		var nextMut game.Mutator
		if err := rows.Scan(&k.ID, &k.Kind, &k.BossIdx, &k.Boss, &k.User, &top, &drops, &nextIdx, &nextVariant, &nextPower, &nextMut, &k.Finisher, &awards, &k.Outcome, &k.Done, &k.At); err != nil {
			return nil, err
		}
		if nextIdx >= 0 {
			next := bossView(nextIdx, game.Raid(nextIdx).With(nextVariant).Scaled(nextPower).Mutated(nextMut), 0)
			k.Next = &next
		}
		if err := json.Unmarshal([]byte(top), &k.Top); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(drops), &k.Drops); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(awards), &k.Awards); err != nil {
			return nil, err
		}
		for i := range k.Drops {
			d := &k.Drops[i]
			d.RarityName, d.Color = d.Rarity.String(), d.Rarity.Color()
			// Kills from before item kinds count by rarity alone.
			d.Notable = d.Rarity.Notable() && (d.Kind == "" || d.Kind == game.KindWeapon || d.Kind == game.KindPet)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}
