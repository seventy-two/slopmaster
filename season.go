package main

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// Seasons (17 Dec 2026, the user: Season 2 resets everyone; it ends when
// the user decides the game needs changing, not on a date).
//
// newSeasonMain makes a fresh database for a new season from the last
// one's (S11): who has joined the page, their sessions (nobody has to log
// in again), bot flags, names and pets carry over; the reading position in
// the message log carries over too, so old chat isn't counted again.
// Everything else starts again, and the old season's final table goes into
// the hall for the Help tab.
//
//	slopmaster newseason -from old.db -to new.db
func newSeasonMain(args []string) {
	fs := flag.NewFlagSet("newseason", flag.ExitOnError)
	from := fs.String("from", "", "the last season's database (read only)")
	to := fs.String("to", "", "the new database to make (must not exist)")
	fs.Parse(args)
	if *from == "" || *to == "" {
		log.Fatal("newseason needs -from and -to")
	}
	if _, err := os.Stat(*to); !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("%s already exists", *to)
	}
	n, err := NewSeason(*from, *to, time.Now())
	if err != nil {
		os.Remove(*to)
		log.Fatal(err)
	}
	log.Printf("season %d in %s: %d players carried over", game.Season, *to, n)
}

// NewSeason makes the database at to for season game.Season from the one at
// from, and says how many players it carried over.
func NewSeason(from, to string, now time.Time) (int, error) {
	if _, err := os.Stat(to); !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("%s already exists", to)
	}
	old, err := sql.Open("sqlite", "file:"+from+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, err
	}
	defer old.Close()
	s, err := OpenStore(to)
	if err != nil {
		return 0, err
	}
	defer s.Close()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	// The new season's first raid boss starts now, and so does the chat
	// clock (R1).
	if _, err := tx.Exec(`UPDATE raids SET started = ?, clock_start = ? WHERE idx = 0`, now.Unix(), now.Unix()); err != nil {
		return 0, err
	}
	if err := setChatClock(tx, now.Unix(), now.Unix()); err != nil {
		return 0, err
	}
	// The log position.
	if v, ok, err := getMeta(old, "cursor"); err != nil {
		return 0, err
	} else if ok {
		if err := setMeta(tx, "cursor", v); err != nil {
			return 0, err
		}
	}

	// Players: names, joined, bot. welcomed stays 0, so each gets a Welcome
	// Pack with their first counted message.
	rows, err := old.Query(`SELECT id, name, joined, bot FROM users`)
	if err != nil {
		return 0, err
	}
	type user struct {
		id, name    string
		joined, bot bool
	}
	var users []user
	for rows.Next() {
		var u user
		if err := rows.Scan(&u.id, &u.name, &u.joined, &u.bot); err != nil {
			rows.Close()
			return 0, err
		}
		users = append(users, u)
	}
	rows.Close()
	for _, u := range users {
		if _, err := tx.Exec(`INSERT INTO users (id, name, joined, bot) VALUES (?, ?, ?, ?)`, u.id, u.name, u.joined, u.bot); err != nil {
			return 0, err
		}
	}

	// Sessions, so nobody has to log in again.
	if _, err := copyRows(old, tx, `SELECT hash, user, expires FROM sessions WHERE expires > ?`,
		`INSERT INTO sessions (hash, user, expires) VALUES (?, ?, ?)`, now.Unix()); err != nil {
		return 0, err
	}
	// Pets: cosmetic, and rare (S11). Worn ones stay worn.
	if _, err := copyRows(old, tx, `SELECT user, slot, rarity, name, affixes, equipped, source, at, kind, data FROM items WHERE kind = 'pet'`,
		`INSERT INTO items (user, slot, rarity, name, affixes, equipped, source, at, kind, data) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		return 0, err
	}

	// The seasons before the last one, from the old database's own hall
	// (Season 3, B1: until then each reset kept only the season just ended,
	// and Season 1's table vanished from Help with Season 2's reset).
	season := game.Season - 1
	if ok, err := hasTable(old, "hall_meta"); err != nil {
		return 0, err
	} else if ok {
		if _, err := copyRows(old, tx, `SELECT season, raids, biggest, ended FROM hall_meta WHERE season < ?`,
			`INSERT INTO hall_meta (season, raids, biggest, ended) VALUES (?, ?, ?, ?)`, season); err != nil {
			return 0, err
		}
		if _, err := copyRows(old, tx, `SELECT season, rank, name, boss, level, raid_dealt, raid_kills, weapon FROM hall WHERE season < ?`,
			`INSERT INTO hall (season, rank, name, boss, level, raid_dealt, raid_kills, weapon) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, season); err != nil {
			return 0, err
		}
	}

	// The old season's final table. Damage on a raid boss counts once it died.
	raids, biggest, err := biggestRaid(old)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`INSERT INTO hall_meta (season, raids, biggest, ended) VALUES (?, ?, ?, ?)`, season, raids, biggest, now.Unix()); err != nil {
		return 0, err
	}
	rows, err = old.Query(`SELECT u.id, u.name, u.ladder, u.xp, u.raid_dealt,
		(SELECT COUNT(*) FROM raid_dmg r JOIN raids ON raids.idx = r.raid WHERE r.user = u.id AND r.dmg > 0 AND raids.ended IS NOT NULL)
		FROM users u WHERE u.messages > 0 ORDER BY u.ladder DESC, u.raid_dealt DESC, u.name`)
	if err != nil {
		return 0, err
	}
	type row struct {
		id, name          string
		ladder, raidKills int
		xp, dealt         int64
	}
	var table []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.name, &r.ladder, &r.xp, &r.dealt, &r.raidKills); err != nil {
			rows.Close()
			return 0, err
		}
		table = append(table, r)
	}
	rows.Close()
	for i, r := range table {
		weapon := ""
		if w, err := worn(old, r.id, "weapon"); err != nil {
			return 0, err
		} else if w != nil {
			weapon = w.Rarity.String() + " " + w.Name()
		}
		if _, err := tx.Exec(`INSERT INTO hall (season, rank, name, boss, level, raid_dealt, raid_kills, weapon) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			season, i+1, r.name, r.ladder+1, game.Level(r.xp), r.dealt, r.raidKills, weapon); err != nil {
			return 0, err
		}
	}
	if err := setMeta(tx, "season", fmt.Sprint(game.Season)); err != nil {
		return 0, err
	}
	return len(users), tx.Commit()
}

// hasTable says whether a database has a table.
func hasTable(q querier, name string) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n)
	return n > 0, err
}

// biggestRaid is how many raid bosses have died and the most hit points one
// of them had as it spawned (B5: raids.dmg held what was left of a boss that
// tired out, so Season 2's biggest read 26 million when an 86 million one had
// died of old age). It works from each boss's size, variant and mutator, so
// it reads databases from before the fix right too.
func biggestRaid(q querier) (int, int64, error) {
	cols := `idx, variant, power, mutator`
	if ok, err := hasColumn(q, "raids", "mutator"); err != nil {
		return 0, 0, err
	} else if !ok { // before migration 27
		cols = `idx, variant, power, ''`
	}
	rows, err := q.Query(`SELECT ` + cols + ` FROM raids WHERE ended IS NOT NULL`)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	n, biggest := 0, int64(0)
	for rows.Next() {
		var idx int
		var v game.Variant
		var power float64
		var mut game.Mutator
		if err := rows.Scan(&idx, &v, &power, &mut); err != nil {
			return 0, 0, err
		}
		n++
		biggest = max(biggest, game.Raid(idx).With(v).Scaled(power).Mutated(mut).HP)
	}
	return n, biggest, rows.Err()
}

// hasColumn says whether a table has a column.
func hasColumn(q querier, table, col string) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, col).Scan(&n)
	return n > 0, err
}

// copyRows copies the rows a query on src gives into dst with insert.
func copyRows(src *sql.DB, dst *sql.Tx, query, insert string, args ...any) (int, error) {
	rows, err := src.Query(query, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	n := 0
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return n, err
		}
		if _, err := dst.Exec(insert, vals...); err != nil {
			return n, err
		}
		n++
	}
	return n, rows.Err()
}

// SeasonHelp is the Help tab's Seasons section (S14): this season's
// scoreboard, then each past season's final table.
func (s *Store) SeasonHelp() (HelpSection, error) {
	sec := HelpSection{ID: "seasons", Title: "Seasons"}
	raids, biggest, err := biggestRaid(s.db)
	if err != nil {
		return sec, err
	}
	wall, err := wallOf(s.db)
	if err != nil {
		return sec, err
	}
	if raids == 0 {
		sec.Blocks = append(sec.Blocks, p("Season %d. No raid boss killed yet. The ladder's wall is at boss %d.", game.Season, wall))
	} else {
		sec.Blocks = append(sec.Blocks,
			p("Season %d. Raid bosses killed: %s. The biggest so far had %s hit points: that's the server's score. The ladder's wall is at boss %d.",
				game.Season, commas(int64(raids)), commas(biggest), wall))
	}
	rows, err := s.db.Query(`SELECT u.name, u.ladder, u.xp,
		(SELECT COUNT(*) FROM raid_dmg r JOIN raids ON raids.idx = r.raid WHERE r.user = u.id AND r.dmg > 0 AND raids.ended IS NOT NULL)
		FROM users u WHERE u.messages > 0 ORDER BY u.ladder DESC, u.raid_dealt DESC, u.name LIMIT 30`)
	if err != nil {
		return sec, err
	}
	var now [][]string
	for rows.Next() {
		var name string
		var ladder, kills int
		var xp int64
		if err := rows.Scan(&name, &ladder, &xp, &kills); err != nil {
			rows.Close()
			return sec, err
		}
		now = append(now, []string{name, fmt.Sprint(ladder + 1), fmt.Sprint(kills), fmt.Sprint(game.Level(xp))})
	}
	rows.Close()
	if len(now) > 0 {
		sec.Blocks = append(sec.Blocks, table([]string{"Player", "Ladder boss", "Raid kills", "Level"}, now))
	}
	led, err := s.LedgerHelp()
	if err != nil {
		return sec, err
	}
	sec.Blocks = append(sec.Blocks, led...)

	type past struct {
		season, raids  int
		biggest, ended int64
	}
	var seasons []past
	rows, err = s.db.Query(`SELECT season, raids, biggest, ended FROM hall_meta ORDER BY season DESC`)
	if err != nil {
		return sec, err
	}
	for rows.Next() {
		var p past
		if err := rows.Scan(&p.season, &p.raids, &p.biggest, &p.ended); err != nil {
			rows.Close()
			return sec, err
		}
		seasons = append(seasons, p)
	}
	rows.Close()
	for _, ps := range seasons {
		sec.Blocks = append(sec.Blocks, p("Season %d ended on %s: %s raid bosses killed, the biggest %s hit points.",
			ps.season, time.Unix(ps.ended, 0).UTC().Format("2 January 2006"), commas(int64(ps.raids)), commas(ps.biggest)))
		rows, err := s.db.Query(`SELECT name, boss, level, raid_dealt, raid_kills, weapon FROM hall WHERE season = ? ORDER BY rank LIMIT 30`, ps.season)
		if err != nil {
			return sec, err
		}
		var t [][]string
		for rows.Next() {
			var name, weapon string
			var boss, level, kills int
			var dealt int64
			if err := rows.Scan(&name, &boss, &level, &dealt, &kills, &weapon); err != nil {
				rows.Close()
				return sec, err
			}
			t = append(t, []string{name, fmt.Sprint(boss), fmt.Sprint(level), commas(dealt), fmt.Sprint(kills), weapon})
		}
		rows.Close()
		sec.Blocks = append(sec.Blocks, table([]string{"Player", "Ladder boss", "Level", "Raid damage", "Raid kills", "Weapon"}, t))
	}
	return sec, nil
}
