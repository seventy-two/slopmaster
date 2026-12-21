package store

import (
	"fmt"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/help"
)

// SeasonHelp is the Help tab's Seasons section (S14): this season's
// scoreboard, then each past season's final table.
func (s *Store) SeasonHelp() (help.Section, error) {
	sec := help.Section{ID: "seasons", Title: "Seasons"}
	raids, biggest, err := biggestRaid(s.db)
	if err != nil {
		return sec, err
	}
	wall, err := wallOf(s.db)
	if err != nil {
		return sec, err
	}
	if raids == 0 {
		sec.Blocks = append(sec.Blocks, help.P("Season %d. No raid boss killed yet. The ladder's wall is at boss %d.", game.Season, wall))
	} else {
		sec.Blocks = append(sec.Blocks,
			help.P("Season %d. Raid bosses killed: %s. The biggest so far had %s hit points: that's the server's score. The ladder's wall is at boss %d.",
				game.Season, help.Commas(int64(raids)), help.Commas(biggest), wall))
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
		sec.Blocks = append(sec.Blocks, help.Table([]string{"Player", "Ladder boss", "Raid kills", "Level"}, now))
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
		sec.Blocks = append(sec.Blocks, help.P("Season %d ended on %s: %s raid bosses killed, the biggest %s hit points.",
			ps.season, time.Unix(ps.ended, 0).UTC().Format("2 January 2006"), help.Commas(int64(ps.raids)), help.Commas(ps.biggest)))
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
			t = append(t, []string{name, fmt.Sprint(boss), fmt.Sprint(level), help.Commas(dealt), fmt.Sprint(kills), weapon})
		}
		rows.Close()
		sec.Blocks = append(sec.Blocks, help.Table([]string{"Player", "Ladder boss", "Level", "Raid damage", "Raid kills", "Weapon"}, t))
	}
	return sec, nil
}

// LedgerHelp is the season ledger as Help blocks: the server's damage by
// source, then messages, artefacts, slopcoin and the most bought things.
func (s *Store) LedgerHelp() ([]help.Block, error) {
	l, err := s.LedgerData()
	if err != nil || l == nil {
		return nil, err
	}
	var raidAll, ladderAll int64
	for _, src := range l.Sources {
		raidAll += src.Raid
		ladderAll += src.Ladder
	}
	share := func(n, all int64) string {
		if all == 0 || n == 0 {
			return "–"
		}
		return fmt.Sprintf("%s (%s)", help.Short(n), help.Pct(float64(n)/float64(all)))
	}
	var dmg [][]string
	for _, src := range l.Sources {
		dmg = append(dmg, []string{src.Name, share(src.Raid, raidAll), share(src.Ladder, ladderAll)})
	}
	var bought []string
	for i, b := range l.Bought {
		if i == 5 {
			break
		}
		bought = append(bought, fmt.Sprintf("%s ×%s", b.Name, help.Commas(b.N)))
	}
	blocks := []help.Block{
		help.P("The ledger: this season's damage by where it came from, since the ledger started (raid damage counts what each message did, even past the boss's last hit point)."),
		help.Table([]string{"Source", "Raid damage", "Your own bosses"}, dmg),
		help.P("Messages counted: %s. Artefacts used: %s. Slopcoin earned: %s; spent: %s. Made in the Forge: %s.",
			help.Commas(l.Msgs), help.Commas(l.Artefacts), help.Commas(l.CoinsEarned), help.Commas(l.CoinsSpent), help.Commas(l.Forge)),
	}
	if len(bought) > 0 {
		blocks = append(blocks, help.P("Most bought in the shop: %s.", strings.Join(bought, ", ")))
	}
	return blocks, nil
}
