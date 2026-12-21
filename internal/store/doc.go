// Package store is the game's state in SQLite and every change to it: hits
// from chat (raid and ladder), poison, the raid boss hitting back, kills
// and loot, players' actions on their bags, the shop, the Melting Pot, the
// Slop Exchange, jobs, the ledger, seasons and the bots' autopilot. It also
// builds the views the page shows (State, SeasonData, Cast).
//
// The rules themselves are in the game package; this package keeps the
// numbers and rolls them with each message's own seed, so the same chat
// always plays out the same way.
//
// Files by subject:
//
//	store.go, migrations.go       opening the database, meta, the schema
//	players.go, sessions.go       users, slopcoin, login sessions
//	items.go                      the bag: stored items and the worn loadout
//	hits.go                       Apply: what one message does
//	raid.go, raid_kill.go         the shared raid boss, its kill and loot
//	ladder.go                     each player's own bosses and the wall
//	attacks.go, vitals.go         the raid boss hitting back, HP
//	poison.go, shadow.go          poison ticks, bots shadowing players
//	chatclock.go, awards.go       raid bosses' age in chat time, raid awards
//	kills.go, events.go           the kill feed and the news for Evelyn
//	actions.go, kits.go, chests.go, artefacts.go, effects.go, sell.go,
//	medkits.go, shop.go           what a player does with their bag
//	exchange.go, pot.go, jobs.go  the Slop Exchange, Melting Pot, daily jobs
//	ledger.go, season*.go         season totals, new seasons, Season tab
//	bots.go                       bots that play
//	views.go, state.go            what the page shows
//	seams.go, testsupport.go      what tests swap out
package store
