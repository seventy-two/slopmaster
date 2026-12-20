package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"strconv"
	"time"

	"github.com/seventy-two/slopmaster/game"
	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	ladder INTEGER NOT NULL DEFAULT 0,     -- current ladder boss
	ladder_dmg INTEGER NOT NULL DEFAULT 0, -- damage on it so far
	dealt INTEGER NOT NULL DEFAULT 0,      -- all ladder damage ever
	messages INTEGER NOT NULL DEFAULT 0,
	crits INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS items (
	id INTEGER PRIMARY KEY,
	user TEXT NOT NULL,
	slot TEXT NOT NULL,
	rarity INTEGER NOT NULL,
	name TEXT NOT NULL,
	affixes TEXT NOT NULL,
	equipped INTEGER NOT NULL DEFAULT 0,
	source TEXT NOT NULL,
	at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS items_user ON items(user);
CREATE TABLE IF NOT EXISTS raids (
	idx INTEGER PRIMARY KEY,
	dmg INTEGER NOT NULL DEFAULT 0,
	started INTEGER NOT NULL,
	ended INTEGER
);
CREATE TABLE IF NOT EXISTS raid_dmg (
	raid INTEGER NOT NULL,
	user TEXT NOT NULL,
	dmg INTEGER NOT NULL,
	PRIMARY KEY (raid, user)
);
CREATE TABLE IF NOT EXISTS kills (
	id INTEGER PRIMARY KEY,
	kind TEXT NOT NULL,       -- raid or ladder
	boss_idx INTEGER NOT NULL,
	boss TEXT NOT NULL,
	user TEXT,                -- ladder kills: whose
	top TEXT NOT NULL,        -- JSON [{name, dmg}]
	drops TEXT NOT NULL,      -- JSON [{name, item, rarity, slot}]
	announce INTEGER NOT NULL,
	at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS hits (
	id INTEGER PRIMARY KEY,
	user TEXT NOT NULL,
	name TEXT NOT NULL,
	raid INTEGER NOT NULL,
	ladder INTEGER NOT NULL,
	crit INTEGER NOT NULL,
	at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS poison (
	id INTEGER PRIMARY KEY,
	user TEXT NOT NULL,
	raid INTEGER NOT NULL,   -- damage this tick does to the raid boss
	ladder INTEGER NOT NULL, -- ...and to the player's own boss
	due INTEGER NOT NULL     -- unix seconds
);
CREATE INDEX IF NOT EXISTS poison_due ON poison(due);
CREATE TABLE IF NOT EXISTS sessions (
	hash TEXT PRIMARY KEY,
	user TEXT NOT NULL,
	expires INTEGER NOT NULL
);
`

// keepHits is how many recent hits are kept for the page's feed.
const keepHits = 200

// keepFinds is how long lucky finds are kept; findsShown how far back the
// You panel lists them.
const (
	keepFinds  = 24 * time.Hour
	findsShown = 30 * time.Minute
)

// Store is the game's state in SQLite.
type Store struct {
	db *sql.DB
}

// OpenStore opens (or creates) the database at path.
func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(on)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; the game is small
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("creating schema: %w", err)
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrating: %w", err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO raids (idx, started, clock_start) VALUES (0, ?, ?)`, time.Now().Unix(), time.Now().Unix()); err != nil {
		db.Close()
		return nil, err
	}
	st := &Store{db: db}
	if err := rollMissingTraits(db); err != nil {
		db.Close()
		return nil, err
	}
	if _, ok, err := getMeta(db, "db_id"); err != nil || !ok {
		b := make([]byte, 8)
		rand.Read(b)
		if err := setMeta(db, "db_id", hex.EncodeToString(b)); err != nil {
			db.Close()
			return nil, err
		}
	}
	return st, nil
}

// DBID names this database: a new (reset) database gets a new one, so
// Evelyn knows to start its kill cursor again.
func (s *Store) DBID() (string, error) {
	v, _, err := getMeta(s.db, "db_id")
	return v, err
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func getMeta(q querier, key string) (string, bool, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func setMeta(q querier, key, value string) error {
	_, err := q.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// querier is a *sql.DB or *sql.Tx.
type querier interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

// Cursor returns where ingesting got to, and whether there is one yet.
func (s *Store) Cursor() (Cursor, bool, error) {
	v, ok, err := getMeta(s.db, "cursor")
	if err != nil || !ok {
		return Cursor{}, false, err
	}
	var c Cursor
	err = json.Unmarshal([]byte(v), &c)
	return c, true, err
}

func setCursor(q querier, c Cursor) error {
	b, _ := json.Marshal(c)
	return setMeta(q, "cursor", string(b))
}

// SetCursor saves the cursor on its own (the first run, which has no hits).
func (s *Store) SetCursor(c Cursor) error { return setCursor(s.db, c) }

// TouchUser records a player and their latest name.
func (s *Store) TouchUser(id, name string) error {
	return touchUser(s.db, id, name)
}

func touchUser(q querier, id, name string) error {
	_, err := q.Exec(`INSERT INTO users (id, name) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET name = excluded.name`, id, name)
	return err
}

// migrations add columns to databases made before them. Each runs once,
// in order; "version" in meta counts how many have.
var migrations = []string{
	// 1: the Weapons of Power loot (9 Dec 2026). Items get a kind and their
	// details as JSON; the old armour and trinkets with made-up bonuses go.
	`ALTER TABLE items ADD COLUMN kind TEXT NOT NULL DEFAULT 'old';
	 ALTER TABLE items ADD COLUMN data TEXT NOT NULL DEFAULT '{}';
	 DELETE FROM items WHERE kind = 'old';
	 ALTER TABLE users ADD COLUMN adrenaline REAL NOT NULL DEFAULT 0;
	 ALTER TABLE users ADD COLUMN boost INTEGER NOT NULL DEFAULT 1;
	 ALTER TABLE users ADD COLUMN boost_until INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE users ADD COLUMN raid_dealt INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE hits ADD COLUMN kind TEXT NOT NULL DEFAULT 'hit';
	 ALTER TABLE hits ADD COLUMN vorpal INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE hits ADD COLUMN found TEXT NOT NULL DEFAULT '';
	 UPDATE users SET raid_dealt = COALESCE((SELECT SUM(dmg) FROM raid_dmg WHERE raid_dmg.user = users.id), 0);`,
	// 2: boss variants (Mega, Mecha, Nuclear, Void).
	`ALTER TABLE raids ADD COLUMN variant TEXT NOT NULL DEFAULT '';
	 ALTER TABLE users ADD COLUMN ladder_variant TEXT NOT NULL DEFAULT '';`,
	// 3: a raid kill remembers the boss that came next, for its one post.
	`ALTER TABLE kills ADD COLUMN next_idx INTEGER NOT NULL DEFAULT -1;
	 ALTER TABLE kills ADD COLUMN next_variant TEXT NOT NULL DEFAULT '';`,
	// 4: whether a player has opened their page (logged in) yet.
	`ALTER TABLE users ADD COLUMN joined INTEGER NOT NULL DEFAULT 0;
	 UPDATE users SET joined = 1 WHERE id IN (SELECT user FROM sessions);`,
	// 5: slopcoin, from selling loot.
	`ALTER TABLE users ADD COLUMN slopcoin INTEGER NOT NULL DEFAULT 0;`,
	// 6: which unique effects fired on a hit (comma-separated).
	`ALTER TABLE hits ADD COLUMN special TEXT NOT NULL DEFAULT '';`,
	// 7: hit points, and raid bosses hitting back (9 Dec 2026). hp -1 is
	// full; hp_at is when hp was stored (it regenerates from then); out is
	// knocked out of the current raid. events are the bosses' attacks, rages
	// and knockouts, for the page and (post = 1) Evelyn.
	`ALTER TABLE users ADD COLUMN hp REAL NOT NULL DEFAULT -1;
	 ALTER TABLE users ADD COLUMN hp_at INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE users ADD COLUMN out INTEGER NOT NULL DEFAULT 0;
	 CREATE TABLE events (
		id INTEGER PRIMARY KEY,
		kind TEXT NOT NULL,  -- attack, rage or knockout
		text TEXT NOT NULL,
		post INTEGER NOT NULL,
		at INTEGER NOT NULL
	 );`,
	// 8: weapon tiers (11 Dec 2026). A raid boss's power is the HP multiplier
	// it spawned with, from its hitters' weapon tiers (game.RaidPower).
	`ALTER TABLE raids ADD COLUMN power REAL NOT NULL DEFAULT 1;`,
	// 9: lucky finds, for the You panel (11 Dec 2026). Kept apart from the
	// hits (only the newest 200 kept) and the bag (used or sold items go),
	// for keepFinds; the last day's finds are copied in from the bag.
	`CREATE TABLE finds (
		id INTEGER PRIMARY KEY,
		user TEXT NOT NULL,
		kind TEXT NOT NULL,
		thing TEXT NOT NULL,
		name TEXT NOT NULL,
		at INTEGER NOT NULL
	 );
	 CREATE INDEX finds_user ON finds(user, at);
	 INSERT INTO finds (user, kind, thing, name, at)
		SELECT user, kind, COALESCE(json_extract(data, '$.thing'), ''), name, at FROM items
		WHERE source = 'a lucky find' AND at > strftime('%s', 'now') - 86400 ORDER BY at;`,
	// 10: Vorpal dry streaks (14 Dec 2026): messages that rolled for Vorpal
	// since the player's last one, shown on their weapon.
	`ALTER TABLE users ADD COLUMN vorpal_dry INTEGER NOT NULL DEFAULT 0;`,
	// 11: guns renamed (14 Dec 2026, game.GunRenames) in weapons and in the
	// names kept in kills, finds and hits.
	`UPDATE items SET name = ` + gunRenamed("name") + `, data = ` + gunRenamed("data") + ` WHERE kind = 'weapon';
	 UPDATE kills SET drops = ` + gunRenamed("drops") + `;
	 UPDATE finds SET name = ` + gunRenamed("name") + `;
	 UPDATE hits SET found = ` + gunRenamed("found") + ` WHERE found != '';`,
	// 12: artefact effects (14 Dec 2026): one of each running per player
	// until its time is up (damage artefacts stay in users.boost).
	`CREATE TABLE effects (
		user TEXT NOT NULL,
		kind TEXT NOT NULL,
		until INTEGER NOT NULL,
		PRIMARY KEY (user, kind)
	 );`,
	// 13: "artifact" spelt "artefact" (14 Dec 2026, the user's ask), in the
	// item kind stored in the bag, kills' drops and finds.
	`UPDATE items SET kind = 'artefact', data = replace(data, '"kind":"arti' || 'fact"', '"kind":"artefact"') WHERE kind = 'arti' || 'fact';
	 UPDATE kills SET drops = replace(drops, '"kind":"arti' || 'fact"', '"kind":"artefact"');
	 UPDATE finds SET kind = 'artefact' WHERE kind = 'arti' || 'fact';`,
	// 14: the Slop Exchange (15 Dec 2026, the user's design): auctions of
	// Weapons of Power. The weapon leaves the bag while listed (data is its
	// item JSON); bids are taken from the bidder at once and handed back
	// when outbid. status: open, sold, unsold or withdrawn.
	`CREATE TABLE listings (
		id INTEGER PRIMARY KEY,
		seller TEXT NOT NULL,
		data TEXT NOT NULL,
		source TEXT NOT NULL,
		min_price INTEGER NOT NULL,
		buyout INTEGER NOT NULL DEFAULT 0,
		bid INTEGER NOT NULL DEFAULT 0,
		bidder TEXT NOT NULL DEFAULT '',
		bids INTEGER NOT NULL DEFAULT 0,
		started INTEGER NOT NULL,
		ends INTEGER NOT NULL,
		status TEXT NOT NULL DEFAULT 'open',
		closed INTEGER NOT NULL DEFAULT 0
	 );
	 CREATE INDEX listings_open ON listings (status, ends);`,
	// 15: XP from raid kills only (the user's design, 15 Dec 2026): each
	// finished raid gives everyone who hit it game.RaidKillXP, the top three
	// by damage double. Backfilled from raid_dmg. Weapon tiers stop counting
	// (old weapons keep "tier" in their JSON, unread).
	`ALTER TABLE users ADD COLUMN xp INTEGER NOT NULL DEFAULT 0;
	 UPDATE users SET xp = COALESCE((SELECT SUM(CASE WHEN (SELECT COUNT(*) FROM raid_dmg o
	     WHERE o.raid = r.raid AND (o.dmg > r.dmg OR (o.dmg = r.dmg AND o.user < r.user))) < 3 THEN 2000 ELSE 1000 END)
	   FROM raid_dmg r JOIN raids ON raids.idx = r.raid WHERE raids.ended IS NOT NULL AND r.user = users.id), 0);`,
	// 16: a Welcome Pack for every player (the user's gift, 15 Dec 2026).
	`INSERT INTO items (user, slot, rarity, name, affixes, kind, data, source, at)
	 SELECT id, '', 0, 'Welcome Pack', '[]', 'chest', '{"id":0,"kind":"chest","rarity":0,"thing":"welcome"}', 'a gift', strftime('%s', 'now') FROM users;`,
	// 17: bots that play (Evelyn and Rosamund, 15 Dec 2026): set on their
	// first counted message; their gear runs on autopilot (bots.go).
	`ALTER TABLE users ADD COLUMN bot INTEGER NOT NULL DEFAULT 0;`,
	// 18: a short form of each boss attack for the page's feed (15 Dec 2026,
	// the user); the full text stays for Discord.
	`ALTER TABLE events ADD COLUMN short TEXT NOT NULL DEFAULT '';`,
	// 19: weaknesses and resistances rolled per boss (15 Dec 2026, the
	// user's design); "" = not rolled yet (rollMissingTraits).
	`ALTER TABLE users ADD COLUMN ladder_traits TEXT NOT NULL DEFAULT '';
	 ALTER TABLE raids ADD COLUMN traits TEXT NOT NULL DEFAULT '';`,
	// 20: review 3 (16 Dec 2026, the user's picks). welcomed: has had a
	// Welcome Pack (everyone so far has); second_wind: the power-up is spent
	// until the player's next ladder kill; last_msg_at: for Opener; deal_day:
	// the day they last bought the shop's daily deal; poison.kind: poison or
	// thorns; kills.finisher: who landed a raid's killing blow.
	`ALTER TABLE users ADD COLUMN welcomed INTEGER NOT NULL DEFAULT 0;
	 UPDATE users SET welcomed = 1;
	 ALTER TABLE users ADD COLUMN second_wind INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE users ADD COLUMN last_msg_at INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE users ADD COLUMN deal_day TEXT NOT NULL DEFAULT '';
	 ALTER TABLE poison ADD COLUMN kind TEXT NOT NULL DEFAULT 'poison';
	 ALTER TABLE kills ADD COLUMN finisher TEXT NOT NULL DEFAULT '';`,
	// 21: Season 2 (17 Dec 2026, S11 and S14): past seasons' final tables,
	// for the Help tab. raids.power is now a raid boss's size (NextRaidSize).
	`CREATE TABLE hall (
		season INTEGER NOT NULL,
		rank INTEGER NOT NULL,
		name TEXT NOT NULL,
		boss INTEGER NOT NULL,      -- furthest ladder boss (from 1)
		level INTEGER NOT NULL,
		raid_dealt INTEGER NOT NULL,
		raid_kills INTEGER NOT NULL, -- raid bosses they hit that died
		weapon TEXT NOT NULL,       -- worn weapon's name
		PRIMARY KEY (season, rank)
	 );
	 CREATE TABLE IF NOT EXISTS hall_meta (season INTEGER PRIMARY KEY, raids INTEGER NOT NULL, biggest INTEGER NOT NULL, ended INTEGER NOT NULL);`,
	// 22: adrenaline no longer fills from chat; a running artefact holds its
	// cost of the bar until it ends (18 Dec 2026, the user).
	`CREATE TABLE reserves (
		id INTEGER PRIMARY KEY,
		user TEXT NOT NULL,
		kind TEXT NOT NULL,   -- the effect, "damage" or "hourglass"
		cost INTEGER NOT NULL,
		until INTEGER NOT NULL
	 );
	 CREATE INDEX reserves_user ON reserves(user);`,
	// 23: poison ticks keep their own dice (B1, 19 Dec 2026): a seed from the
	// message that queued them. 0 for ticks queued before (see ApplyPoison).
	`ALTER TABLE poison ADD COLUMN seed INTEGER NOT NULL DEFAULT 0;`,
	// 24: adrenaline holds that have ended (B7): harmless but never cleared.
	`DELETE FROM reserves WHERE until <= CAST(strftime('%s', 'now') AS INTEGER);`,
	// 25: the wall moves 2 bosses a raid kill, not 5 (T7). It carries on from
	// where it is (game.Wall with 5 a kill) so nobody's boss jumps past it.
	// A database with no raid yet starts from game.WallStart as usual.
	`INSERT OR REPLACE INTO meta (key, value)
	 SELECT 'wall_base', (10 + 5 * idx) || ',' || idx FROM raids WHERE ended IS NULL ORDER BY idx DESC LIMIT 1;`,
	// 26: raid awards (M2): each player's messages, biggest message, revives
	// and attacks taken on a raid fight, who landed its first hit, and the
	// awards a kill handed out (JSON [{award, name}]).
	`ALTER TABLE raid_dmg ADD COLUMN msgs INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE raid_dmg ADD COLUMN best INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE raid_dmg ADD COLUMN revives INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE raid_dmg ADD COLUMN sweeps INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE raids ADD COLUMN first_blood TEXT NOT NULL DEFAULT '';
	 ALTER TABLE kills ADD COLUMN awards TEXT NOT NULL DEFAULT '[]';`,
	// 27: raid boss mutators (M3), rolled at spawn; '' for none.
	`ALTER TABLE raids ADD COLUMN mutator TEXT NOT NULL DEFAULT '';`,
	// 28: daily jobs (M6): each player's count on each of a day's jobs
	// (game.DailyJobs, by index), and whether they've been paid.
	`CREATE TABLE jobs (
		day TEXT NOT NULL,
		job INTEGER NOT NULL,
		user TEXT NOT NULL,
		n INTEGER NOT NULL DEFAULT 0,
		paid INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (day, job, user)
	);`,
	// 29: the season ledger (M7): running totals a player and day (UTC).
	`CREATE TABLE ledger (
		day TEXT NOT NULL,
		user TEXT NOT NULL,
		key TEXT NOT NULL,
		n INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (day, user, key)
	);`,
	// 30: Season 3, B3: a poison or Thorns tick remembers which raid boss it
	// was queued on, so one for a boss that has died doesn't land on the
	// next (-1: queued before this).
	`ALTER TABLE poison ADD COLUMN raid_idx INTEGER NOT NULL DEFAULT -1;`,
	// 31: Season 3, R1: raid bosses age on chat time. meta chat_clock is
	// "<clock>,<at>": the chat clock (seconds) at the last message from a
	// person, and when that was. It starts at the wall clock, so a boss
	// already up keeps its age; raids.clock_start is the chat clock when a
	// boss arrived.
	`ALTER TABLE raids ADD COLUMN clock_start INTEGER;
	 UPDATE raids SET clock_start = started;
	 INSERT OR IGNORE INTO meta (key, value) VALUES ('chat_clock', strftime('%s', 'now') || ',' || strftime('%s', 'now'));`,
	// 32: the Melting Pot (20 Dec 2026): each player's points in each pot
	// (kind: powerup or artefact) and how many things went in.
	`CREATE TABLE pots (
		user TEXT NOT NULL,
		kind TEXT NOT NULL,
		points INTEGER NOT NULL DEFAULT 0,
		n INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (user, kind)
	);`,
	// 32: Season 3, R2: how a raid boss ended (killed, wounded or escaped;
	// '' before this and for ladder kills) and the share of it players did.
	`ALTER TABLE kills ADD COLUMN outcome TEXT NOT NULL DEFAULT '';
	 ALTER TABLE kills ADD COLUMN done REAL NOT NULL DEFAULT 1;`,
	// 33: Season 3, R3: how much of a raid boss was Vorpal, Mega Vorpal or
	// Thunderclap slices, left out when sizing the next one.
	`ALTER TABLE raids ADD COLUMN slices INTEGER NOT NULL DEFAULT 0;`,
	// 34: Season 3, R4: Overheat. Each player's raid damage in the current
	// window (heat) and when the window opened (heat_at, unix seconds).
	`ALTER TABLE raid_dmg ADD COLUMN heat INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE raid_dmg ADD COLUMN heat_at INTEGER NOT NULL DEFAULT 0;`,
}

// gunRenamed is SQL for a text column with every gun renamed at once (via
// placeholders, as some new names are other guns' old ones).
func gunRenamed(col string) string {
	expr := col
	for i, r := range game.GunRenames {
		expr = fmt.Sprintf("replace(%s, '%s', '#gun%d#')", expr, r[0], i)
	}
	for i, r := range game.GunRenames {
		expr = fmt.Sprintf("replace(%s, '#gun%d#', '%s')", expr, i, r[1])
	}
	return expr
}

func migrate(db *sql.DB) error {
	v, _, err := getMeta(db, "version")
	if err != nil {
		return err
	}
	done, _ := strconv.Atoi(v)
	for i := done; i < len(migrations); i++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if err := setMeta(tx, "version", strconv.Itoa(i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// StoredItem is an item in a bag, with where it stands.
type StoredItem struct {
	game.Item
	Equipped bool
	Source   string
}

// items reads a player's items matching a condition on the items table.
func items(q querier, user, where string, args ...any) ([]StoredItem, error) {
	rows, err := q.Query(`SELECT id, data, equipped, source FROM items WHERE user = ? `+where+` ORDER BY id DESC`,
		append([]any{user}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredItem
	for rows.Next() {
		var it StoredItem
		var id int64
		var data string
		if err := rows.Scan(&id, &data, &it.Equipped, &it.Source); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &it.Item); err != nil {
			return nil, err
		}
		it.ID = id
		out = append(out, it)
	}
	return out, rows.Err()
}

// item reads one of a player's items, or ErrNotYours.
func item(q querier, user string, id int64) (StoredItem, error) {
	its, err := items(q, user, `AND id = ?`, id)
	if err != nil {
		return StoredItem{}, err
	}
	if len(its) == 0 {
		return StoredItem{}, ErrNotYours
	}
	return its[0], nil
}

// worn is the item a player wears in a slot, or nil.
func worn(q querier, user, slot string) (*StoredItem, error) {
	its, err := items(q, user, `AND equipped = 1 AND slot = ?`, slot)
	if err != nil || len(its) == 0 {
		return nil, err
	}
	return &its[0], nil
}

// wornWeapon is the weapon a player wears, or nil.
func wornWeapon(q querier, user string) (*game.Weapon, error) {
	it, err := worn(q, user, "weapon")
	if err != nil || it == nil {
		return nil, err
	}
	return it.Weapon, nil
}

func addItem(q querier, user string, it game.Item, source string, at time.Time) (int64, error) {
	it.ID = 0
	b, _ := json.Marshal(it)
	res, err := q.Exec(`INSERT INTO items (user, slot, rarity, name, affixes, kind, data, source, at) VALUES (?, ?, ?, ?, '[]', ?, ?, ?, ?)`,
		user, it.Slot(), it.Rarity, it.Name(), it.Kind, string(b), source, at.Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// saveItem writes back an item's details (after identifying, slotting...).
func saveItem(q querier, it game.Item) error {
	id := it.ID
	it.ID = 0
	b, _ := json.Marshal(it)
	_, err := q.Exec(`UPDATE items SET data = ?, name = ? WHERE id = ?`, string(b), it.Name(), id)
	return err
}

func deleteItem(q querier, id int64) error {
	_, err := q.Exec(`DELETE FROM items WHERE id = ?`, id)
	return err
}

// ErrNotYours is returned for an item that isn't the player's.
var ErrNotYours = errors.New("no such item")

// Join marks a player as having opened their page (with a link from /slop).
func (s *Store) Join(id, name string) error {
	if err := touchUser(s.db, id, name); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE users SET joined = 1 WHERE id = ?`, id)
	return err
}

// SessionLife is how long a login lasts.
const SessionLife = 90 * 24 * time.Hour

// NewSession makes a login for a player and returns its secret token.
func (s *Store) NewSession(user string, now time.Time) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	_, err := s.db.Exec(`INSERT INTO sessions (hash, user, expires) VALUES (?, ?, ?)`,
		hashToken(token), user, now.Add(SessionLife).Unix())
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(`DELETE FROM sessions WHERE expires < ?`, now.Unix())
	return token, err
}

// SessionUser is the player a session token belongs to, or "" if none.
func (s *Store) SessionUser(token string, now time.Time) (string, error) {
	if token == "" {
		return "", nil
	}
	var user string
	err := s.db.QueryRow(`SELECT user FROM sessions WHERE hash = ? AND expires > ?`, hashToken(token), now.Unix()).Scan(&user)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return user, err
}

// EndSession logs a session out.
func (s *Store) EndSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE hash = ?`, hashToken(token))
	return err
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// rollMissingTraits gives every current boss without weaknesses and
// resistances its roll: bosses from before traits, and the first raid boss.
func rollMissingTraits(db *sql.DB) error {
	rng := mrand.New(mrand.NewPCG(uint64(time.Now().UnixNano()), 19))
	for _, q := range []struct{ sel, upd string }{
		{`SELECT id FROM users WHERE ladder_traits = ''`, `UPDATE users SET ladder_traits = ? WHERE id = ?`},
		{`SELECT CAST(idx AS TEXT) FROM raids WHERE traits = '' AND ended IS NULL`, `UPDATE raids SET traits = ? WHERE idx = ?`},
	} {
		rows, err := db.Query(q.sel)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			if _, err := db.Exec(q.upd, rollTraits(rng).Encode(), id); err != nil {
				return err
			}
		}
	}
	return nil
}
