package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/seventy-two/slopmaster/internal/store"
)

// World is where every setup is tried: the same bosses, level and gun tier,
// held still, so nothing but the setup differs between two runs.
type World struct {
	Boss  int     `json:"boss"`  // the player's own boss, from 1
	Wall  int     `json:"wall"`  // the ladder's wall
	Tier  int     `json:"tier"`  // the gun's
	Level int     `json:"level"` // the player's
	Raid  float64 `json:"raid"`  // the raid boss's size (raids.power)
}

// Result is what one setup did, over every tape.
type Result struct {
	Group   string             `json:"group"`
	Name    string             `json:"name"`
	Rarity  float64            `json:"rarity"`
	Msgs    int                `json:"msgs"`
	Kills   int                `json:"kills"`  // own bosses killed
	Ladder  map[string]float64 `json:"ladder"` // damage a message by source
	Raid    map[string]float64 `json:"raid"`
	Players []float64          `json:"players"` // ladder damage a message, a tape each
}

func sum(m map[string]float64) (n float64) {
	for _, v := range m {
		n += v
	}
	return n
}

const player = "sim"

// start is when every tape begins: noon, on a day with nothing special.
var start = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// run plays one tape with one setup, through the game's own code, in a
// database of its own.
func run(dir string, w World, s Setup, t Tape, seed uint64) (kills, msgs int, dmg map[string]float64, err error) {
	path := filepath.Join(dir, fmt.Sprintf("%d.db", time.Now().UnixNano()))
	st, err := store.OpenStore(path)
	if err != nil {
		return 0, 0, nil, err
	}
	defer func() {
		st.Close()
		for _, x := range []string{"", "-wal", "-shm"} {
			os.Remove(path + x)
		}
	}()
	gun, err := s.gun(w.Tier)
	if err != nil {
		return 0, 0, nil, err
	}
	id, err := st.GiveForTest(player, gun)
	if err != nil {
		return 0, 0, nil, err
	}
	if _, err := st.Use(player, id, start); err != nil {
		return 0, 0, nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, 0, nil, err
	}
	defer db.Close()
	if err := hold(db, w, s); err != nil {
		return 0, 0, nil, err
	}

	// Poison and thorns fall due between messages, as they do live.
	due, err := db.Prepare(`SELECT COALESCE(MIN(due), 0) FROM poison`)
	if err != nil {
		return 0, 0, nil, err
	}
	defer due.Close()
	poisonTo := func(at time.Time) error {
		for {
			var next int64
			if err := due.QueryRow().Scan(&next); err != nil {
				return err
			}
			if next == 0 || next > at.Unix() {
				return nil
			}
			if _, err := st.ApplyPoison(time.Unix(next, 0).UTC()); err != nil {
				return err
			}
		}
	}
	last := start
	for i, b := range t.Beats {
		at := start.Add(time.Duration(b.At) * time.Second)
		if err := poisonTo(at); err != nil {
			return 0, 0, nil, err
		}
		last = at
		h := ingest.Hit{MsgID: seed<<32 | uint64(i+1), UserID: player, Name: player, Chars: b.Chars, Reply: b.Reply, Voice: b.Voice, At: at}
		if err := st.Apply([]ingest.Hit{h}, ingest.Cursor{}); err != nil {
			return 0, 0, nil, err
		}
		if !b.Voice {
			msgs++
		}
	}
	if err := poisonTo(last.Add(time.Hour)); err != nil {
		return 0, 0, nil, err
	}

	dmg = map[string]float64{}
	rows, err := db.Query(`SELECT key, SUM(n) FROM ledger WHERE user = ? AND (key LIKE 'raid:%' OR key LIKE 'ladder:%') GROUP BY key`, player)
	if err != nil {
		return 0, 0, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n float64
		if err := rows.Scan(&k, &n); err != nil {
			return 0, 0, nil, err
		}
		dmg[k] = n
	}
	if err := rows.Err(); err != nil {
		return 0, 0, nil, err
	}
	err = db.QueryRow(`SELECT COALESCE(SUM(n), 0) FROM sim_kills`).Scan(&kills)
	return kills, msgs, dmg, err
}

// hold puts the player in the world and pins it there with triggers: a dead
// boss of theirs comes back the same, so does the raid boss, loot vanishes
// and levels stand still. The game's own code runs unchanged on top.
func hold(db *sql.DB, w World, s Setup) error {
	wall := fmt.Sprintf(`(SELECT '%d,' || COALESCE(MAX(idx), 0) FROM raids WHERE ended IS NULL)`, w.Wall)
	const far = 1 << 40
	stmts := []string{
		`PRAGMA synchronous = OFF`,
		`CREATE TABLE sim_kills (n INTEGER)`,
		fmt.Sprintf(`UPDATE users SET joined = 1, welcomed = 1, ladder = %d, ladder_dmg = 0, ladder_variant = '', ladder_traits = '', xp = %d`, w.Boss-1, game.LevelXP(w.Level)),
		fmt.Sprintf(`UPDATE raids SET power = %f, variant = '', traits = '', mutator = '', level = 0, started = %d, clock_start = %d`, w.Raid, start.Unix(), start.Unix()),
		fmt.Sprintf(`INSERT OR REPLACE INTO meta (key, value) VALUES ('chat_clock', '%d,%d'), ('wall_base', %s)`, start.Unix(), start.Unix(), wall),
		fmt.Sprintf(`CREATE TRIGGER sim_ladder AFTER UPDATE OF ladder ON users WHEN NEW.ladder <> %d BEGIN
			INSERT INTO sim_kills VALUES (NEW.ladder - %[1]d);
			UPDATE users SET ladder = %[1]d, ladder_variant = '', ladder_traits = '' WHERE id = NEW.id; END`, w.Boss-1),
		fmt.Sprintf(`CREATE TRIGGER sim_level AFTER UPDATE OF xp ON users WHEN NEW.xp <> %d BEGIN
			UPDATE users SET xp = %[1]d WHERE id = NEW.id; END`, game.LevelXP(w.Level)),
		fmt.Sprintf(`CREATE TRIGGER sim_raid AFTER INSERT ON raids BEGIN
			UPDATE raids SET power = %f, variant = '', traits = '', mutator = '', level = 0 WHERE idx = NEW.idx;
			UPDATE meta SET value = '%d,' || NEW.idx WHERE key = 'wall_base'; END`, w.Raid, w.Wall),
		`CREATE TRIGGER sim_loot AFTER INSERT ON items BEGIN DELETE FROM items WHERE id = NEW.id; END`,
		// Raid attacks never knock anyone out, as if a Shield always ran, but
		// Thorns still answers them.
		fmt.Sprintf(`INSERT INTO effects (user, kind, until) VALUES ('%s', 'shield', %d)`, player, far),
	}
	for _, a := range s.Running {
		t := game.Things[a]
		if t.Effect == game.EffectDamage {
			stmts = append(stmts, fmt.Sprintf(`UPDATE users SET boost = %d, boost_until = %d`, t.Boost, far))
		} else {
			stmts = append(stmts, fmt.Sprintf(`INSERT OR REPLACE INTO effects (user, kind, until) VALUES ('%s', '%s', %d)`, player, t.Effect, far))
		}
	}
	if len(s.Grid) > 0 {
		nodes := strings.Trim(strings.ReplaceAll(fmt.Sprint(s.Grid), " ", ","), "[]")
		stmts = append(stmts, fmt.Sprintf(`INSERT OR REPLACE INTO grid (user, start, pos, nodes) VALUES ('%s', 0, %d, '[%s]')`, player, s.Grid[0], nodes))
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("%s: %w", strings.Fields(q)[0]+" "+strings.Fields(q)[1], err)
		}
	}
	return nil
}
