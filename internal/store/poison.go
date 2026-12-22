package store

import (
	"math/rand/v2"
	"time"
)

// Poison is dealt in PoisonTicks ticks, PoisonEvery apart, after the hit.
const (
	PoisonTicks = 4
	PoisonEvery = 30 * time.Second
)

// ApplyPoison deals the poison ticks that are due and says how many.
func (s *Store) ApplyPoison(now time.Time) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT p.id, p.user, u.name, p.raid, p.ladder, p.kind, p.due, p.seed, p.raid_idx FROM poison p JOIN users u ON u.id = p.user
		WHERE p.due <= ? ORDER BY p.due, p.id`, now.Unix())
	if err != nil {
		return 0, err
	}
	type tick struct {
		id               int64
		user, name, kind string
		raid, ladder     int64
		due, seed        int64
		raidIdx          int // the raid boss it was queued on (-1: from before B3)
	}
	var ticks []tick
	for rows.Next() {
		var t tick
		if err := rows.Scan(&t.id, &t.user, &t.name, &t.raid, &t.ladder, &t.kind, &t.due, &t.seed, &t.raidIdx); err != nil {
			rows.Close()
			return 0, err
		}
		ticks = append(ticks, t)
	}
	rows.Close()
	if len(ticks) == 0 {
		return 0, nil
	}
	for _, t := range ticks {
		// Each tick's dice come from the message (or attack) that queued it
		// and the tick's number. They used to come from the row's ID, which
		// starts again at 1 whenever the queue empties, so the same few
		// rolls (and the same Legendary gun) came up over and over (B1).
		seed := uint64(t.seed)
		if seed == 0 { // queued before seeds were kept
			seed = uint64(tickSeed(uint64(t.id), uint64(t.due)))
		}
		rng := rand.New(rand.NewPCG(seed, rngSalt^0xbad))
		if v, err := loadVitals(tx, t.user, now); err != nil {
			return 0, err
		} else if v.out {
			t.raid = 0
		}
		idx, _, _, err := currentRaid(tx)
		if err != nil {
			return 0, err
		}
		if ok, err := raidArrived(tx, idx, now); err != nil {
			return 0, err
		} else if !ok {
			t.raid = 0 // the next raid boss isn't here yet (T6)
		} else if t.raidIdx >= 0 && t.raidIdx != idx {
			t.raid = 0 // queued on a raid boss that has since died (B3)
		}
		landed, err := dealRaidAs(tx, t.user, t.raid, t.kind != "thorns", rng, now)
		if err != nil {
			return 0, err
		}
		if _, err := dealLadder(tx, t.user, t.ladder, rng, now); err != nil {
			return 0, err
		}
		// Booked at what landed: a tick cut short by a kill only counts its
		// part (B6).
		if err := ledger(tx, t.user, now, "raid:"+t.kind, landed, "ladder:"+t.kind, t.ladder); err != nil {
			return 0, err
		}
		if err := bookRaidDmg(tx, idx, t.user, []sourceDmg{{t.kind, landed}}); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`INSERT INTO hits (user, name, raid, ladder, crit, kind, at) VALUES (?, ?, ?, ?, 0, ?, ?)`,
			t.user, t.name, landed, t.ladder, t.kind, now.Unix()); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`DELETE FROM poison WHERE id = ?`, t.id); err != nil {
			return 0, err
		}
	}
	if err := pruneHits(tx); err != nil {
		return 0, err
	}
	return len(ticks), tx.Commit()
}

// tickSeed mixes two numbers into a poison tick's seed (splitmix64), never 0.
func tickSeed(a, b uint64) int64 {
	x := a*0x9e3779b97f4a7c15 + b + 0x632be59bd9b4e019
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	x ^= x >> 31
	if x == 0 {
		x = 1
	}
	return int64(x)
}
