package store

// countVorpal books one message's roll for a Vorpal (or a Mega Vorpal): the
// dry streak, and the season's rolls, hits (its echoes can add some) and
// longest streak.
func countVorpal(q querier, user string, mega bool, hits int) error {
	col := "vorpal_dry"
	if mega {
		col = "mega_dry"
	}
	set := col + " + 1"
	if hits > 0 {
		set = "0"
	}
	if _, err := q.Exec(`UPDATE users SET `+col+` = `+set+` WHERE id = ?`, user); err != nil {
		return err
	}
	_, err := q.Exec(`INSERT INTO vorpals (user, mega, rolls, hits, best)
		SELECT id, ?1, 1, ?2, `+col+` FROM users WHERE id = ?3
		ON CONFLICT (user, mega) DO UPDATE SET rolls = rolls + 1, hits = hits + excluded.hits, best = MAX(best, excluded.best)`,
		boolInt(mega), hits, user)
	return err
}

// VorpalRow is a player's season with one kind of Vorpal.
type VorpalRow struct {
	Name  string `json:"name"`
	Rolls int64  `json:"rolls"`
	Hits  int64  `json:"hits"`
	Best  int64  `json:"best"` // longest dry streak
	Dry   int64  `json:"dry"`  // the streak they're on
	Me    bool   `json:"me,omitempty"`
}

// VorpalsView is the Season tab's Vorpal card, most rolls first.
type VorpalsView struct {
	Vorpal []VorpalRow `json:"vorpal"`
	Mega   []VorpalRow `json:"mega"`
}

func (s *Store) vorpals(user string) (VorpalsView, error) {
	v := VorpalsView{Vorpal: []VorpalRow{}, Mega: []VorpalRow{}}
	rows, err := s.db.Query(`SELECT u.name, v.mega, v.rolls, v.hits, v.best, CASE v.mega WHEN 1 THEN u.mega_dry ELSE u.vorpal_dry END, u.id = ?
		FROM vorpals v JOIN users u ON u.id = v.user ORDER BY v.rolls DESC, v.best DESC, u.name`, user)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var r VorpalRow
		var mega bool
		if err := rows.Scan(&r.Name, &mega, &r.Rolls, &r.Hits, &r.Best, &r.Dry, &r.Me); err != nil {
			return v, err
		}
		if mega {
			v.Mega = append(v.Mega, r)
		} else {
			v.Vorpal = append(v.Vorpal, r)
		}
	}
	return v, rows.Err()
}
