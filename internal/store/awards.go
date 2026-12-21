package store

// Raid awards (the Season 2 review, M2, the user's yes): every raid kill
// hands out a few named awards, UT2004 announcer style, each worth one
// extra drop, as the Finisher's killing blow is. Two of them (First Blood
// and Chatterbox) don't depend on gear at all, so anyone can win them.

// Award is one award on a raid kill and who won it.
type Award struct {
	Award string `json:"award"`
	Name  string `json:"name"`
	ID    string `json:"-"`
}

// The awards, in the order they're shown.
const (
	AwardFirstBlood  = "First Blood"  // the first hit on the boss
	AwardChatterbox  = "Chatterbox"   // the most messages that hit it
	AwardHeadShot    = "Head Shot"    // the biggest single message on it
	AwardMedic       = "Medic"        // the most knocked-out friends revived
	AwardPunchingBag = "Punching Bag" // the most of its attacks taken
	// AwardLastMan goes to everyone still standing when a Last Man Standing
	// raid boss dies (the mutator, M3).
	AwardLastMan = "Last Man Standing"
)

// fighter is what the awards look at for one person in a raid fight.
type fighter struct {
	id, name              string
	dmg, best             int64
	msgs, revives, sweeps int
	first                 bool // landed the first hit
}

// raidAwards picks the awards from the people (not bots) who hurt the
// boss, in damage order: each goes to the most of its kind, ties to the
// bigger damage, and none for nothing (no revives, no Medic).
func raidAwards(fs []fighter) []Award {
	var out []Award
	best := func(award string, score func(f fighter) int64) {
		var win *fighter
		var top int64
		for i := range fs {
			if s := score(fs[i]); s > top {
				win, top = &fs[i], s
			}
		}
		if win != nil {
			out = append(out, Award{Award: award, Name: win.name, ID: win.id})
		}
	}
	best(AwardFirstBlood, func(f fighter) int64 { return int64(boolInt(f.first)) })
	best(AwardChatterbox, func(f fighter) int64 { return int64(f.msgs) })
	best(AwardHeadShot, func(f fighter) int64 { return f.best })
	best(AwardMedic, func(f fighter) int64 { return int64(f.revives) })
	best(AwardPunchingBag, func(f fighter) int64 { return int64(f.sweeps) })
	return out
}

// raidStat adds to a player's numbers on a raid fight (for the awards),
// making their row if they have none yet (it holds no damage until they
// do some, and only players who hurt the boss count).
func raidStat(q querier, idx int, user, set string, args ...any) error {
	if _, err := q.Exec(`INSERT INTO raid_dmg (raid, user, dmg) VALUES (?, ?, 0) ON CONFLICT(raid, user) DO NOTHING`, idx, user); err != nil {
		return err
	}
	_, err := q.Exec(`UPDATE raid_dmg SET `+set+` WHERE raid = ? AND user = ?`, append(args, idx, user)...)
	return err
}
