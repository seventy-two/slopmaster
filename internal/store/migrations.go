package store

import (
	"database/sql"
	"fmt"
	mrand "math/rand/v2"
	"strconv"
	"time"

	"github.com/seventy-two/slopmaster/game"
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
	// 35: the You tab in Recent (22 Dec 2026, the user): every drop a player
	// gets, kept after it's used or sold, and who each event happened to
	// (",id,id,"; '' before this). Filled in from the season so far: boss
	// drops from the kills, the rest from what's still in the bags.
	`CREATE TABLE drops (
		id INTEGER PRIMARY KEY,
		user TEXT NOT NULL,
		kind TEXT NOT NULL,
		rarity INTEGER NOT NULL,
		name TEXT NOT NULL,
		source TEXT NOT NULL, -- a boss's name, "a lucky find", "a Power-up Chest"...
		at INTEGER NOT NULL
	 );
	 CREATE INDEX drops_user ON drops(user, at);
	 ALTER TABLE events ADD COLUMN who TEXT NOT NULL DEFAULT '';
	 INSERT INTO drops (user, kind, rarity, name, source, at)
		SELECT user, kind, rarity, name, source, at FROM (
			SELECT COALESCE(k.user, (SELECT id FROM users WHERE name = json_extract(d.value, '$.name'))) AS user,
				COALESCE(json_extract(d.value, '$.kind'), '') AS kind, COALESCE(json_extract(d.value, '$.rarity'), 0) AS rarity,
				COALESCE(json_extract(d.value, '$.item'), '') AS name, k.boss AS source, k.at AS at
			FROM kills k, json_each(k.drops) d
			UNION ALL
			SELECT user, kind, rarity, name, source, at FROM items
			WHERE source != 'the Slop Exchange' AND source NOT IN (SELECT boss FROM kills)
				AND at >= (SELECT MIN(started) FROM raids)
		) WHERE user IS NOT NULL ORDER BY at;`,
	// 36: raid damage by the hour, for the You tab (22 Dec 2026, the user).
	// Kept by a trigger, so every kind of hit counts; the hits themselves
	// are pruned (keepHits). Starts from the hits still there.
	`CREATE TABLE hourly (
		user TEXT NOT NULL,
		hour INTEGER NOT NULL, -- unix seconds it began
		raid INTEGER NOT NULL DEFAULT 0,
		msgs INTEGER NOT NULL DEFAULT 0,
		crits INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (user, hour)
	 );
	 INSERT INTO hourly (user, hour, raid, msgs, crits)
		SELECT user, at - at % 3600, SUM(raid), SUM(kind = 'hit'), SUM(crit) FROM hits GROUP BY 1, 2;
	 CREATE TRIGGER hits_hourly AFTER INSERT ON hits BEGIN
		INSERT INTO hourly (user, hour, raid, msgs, crits)
			VALUES (NEW.user, NEW.at - NEW.at % 3600, NEW.raid, NEW.kind = 'hit', NEW.crit)
			ON CONFLICT (user, hour) DO UPDATE SET raid = raid + excluded.raid, msgs = msgs + excluded.msgs, crits = crits + excluded.crits;
	 END;`,
	// 37: where the damage on each player's own boss came from (22 Dec 2026,
	// the user), for Your boss. Only the boss they're on is kept; what's on
	// it already is "earlier", as nobody knows.
	`CREATE TABLE boss_dmg (
		user TEXT NOT NULL,
		ladder INTEGER NOT NULL,
		source TEXT NOT NULL, -- as in the ledger's ladder:<source>
		n INTEGER NOT NULL,
		PRIMARY KEY (user, ladder, source)
	 );
	 INSERT INTO boss_dmg (user, ladder, source, n) SELECT id, ladder, 'earlier', ladder_dmg FROM users WHERE ladder_dmg > 0;`,
	// 38: Mega Vorpal's own dry streak (22 Dec 2026, the user): messages that
	// rolled for it since the last one.
	`ALTER TABLE users ADD COLUMN mega_dry INTEGER NOT NULL DEFAULT 0;`,
	// 39: where each player's damage on the raid boss came from (22 Dec 2026,
	// the user), for a hover on Top damage. Only the boss that's up is kept;
	// what's on it already is "earlier".
	`CREATE TABLE raid_src (
		raid INTEGER NOT NULL,
		user TEXT NOT NULL,
		source TEXT NOT NULL, -- as in the ledger's raid:<source>
		n INTEGER NOT NULL,
		PRIMARY KEY (raid, user, source)
	 );
	 INSERT INTO raid_src (raid, user, source, n) SELECT raid, user, 'earlier', dmg FROM raid_dmg
		WHERE dmg > 0 AND raid = (SELECT MAX(idx) FROM raids);`,
	// 40: Vorpal rolls, hits and longest dry streaks for the Season tab (22
	// Dec 2026, the user). Rolls count from here; streaks already running
	// are kept.
	`CREATE TABLE vorpals (
		user TEXT NOT NULL,
		mega INTEGER NOT NULL, -- 1 for Mega Vorpal
		rolls INTEGER NOT NULL DEFAULT 0,
		hits INTEGER NOT NULL DEFAULT 0,
		best INTEGER NOT NULL DEFAULT 0, -- the most rolls in a row without one
		PRIMARY KEY (user, mega)
	 );
	 INSERT INTO vorpals (user, mega, best) SELECT id, 0, vorpal_dry FROM users WHERE vorpal_dry > 0;
	 INSERT INTO vorpals (user, mega, best) SELECT id, 1, mega_dry FROM users WHERE mega_dry > 0;`,
	// 41: the next raid boss comes back down to a size guns can take in
	// RaidTargetHours (22 Dec 2026: ~70M gun damage an hour of chat, so
	// 250M HP): see raid_resize.go.
	`INSERT INTO meta (key, value) SELECT 'raid_resize', '50000' FROM raids WHERE ended IS NULL AND power > 1000000;`,
	// 42: the level a raid boss fights at (0: each player's own, as the ones
	// before it did).
	`ALTER TABLE raids ADD COLUMN level INTEGER NOT NULL DEFAULT 0;`,
	// 43: the Slop Grid (grid.go), and what two of its abilities remember:
	// a rage survived (Unbroken), and an attack a Medkit blocks (Field Medic).
	`CREATE TABLE grid (user TEXT PRIMARY KEY, start INTEGER NOT NULL DEFAULT -1, pos INTEGER NOT NULL DEFAULT -1,
		nodes TEXT NOT NULL DEFAULT '[]', keys INTEGER NOT NULL DEFAULT 0, resets INTEGER NOT NULL DEFAULT 0);
	 ALTER TABLE raid_dmg ADD COLUMN unbroken INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE users ADD COLUMN medic INTEGER NOT NULL DEFAULT 0;`,
	// 44: the wiki (23 Dec 2026, the user): every version players saved of
	// every page; the newest is the page. The ready-made pages are in
	// internal/wiki until somebody edits them.
	`CREATE TABLE wiki (
		id INTEGER PRIMARY KEY,
		slug TEXT NOT NULL,
		title TEXT NOT NULL,
		grp TEXT NOT NULL,
		icon TEXT NOT NULL,
		summary TEXT NOT NULL,
		body TEXT NOT NULL,
		user TEXT NOT NULL,
		note TEXT NOT NULL DEFAULT '', -- what they said they changed
		gone INTEGER NOT NULL DEFAULT 0, -- 1: this version deleted the page
		at INTEGER NOT NULL
	 );
	 CREATE INDEX wiki_slug ON wiki (slug, id);`,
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
