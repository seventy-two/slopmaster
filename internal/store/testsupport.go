package store

import (
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// Test support, shared by this package's tests and the web package's (which
// can't reach the seams): a fresh database with the game's random and timed
// rules switched off, so every damage figure stays put. Nothing in the game
// calls these.

// TestEpoch is when test hits land: the first raid boss spawned then.
var TestEpoch = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// OpenTest opens a new database at path the way the tests want it. It sets
// package-wide seams, so only tests may call it.
func OpenTest(path string) (*Store, error) {
	// Neutral bosses: weaknesses and resistances are random and would move
	// every damage figure. TestBossTraits turns them on.
	rollTraits = func(game.RNG) game.Traits { return game.Traits{} }
	// No mutators either; TestMutators turns them on.
	rollMutator = func(game.RNG) game.Mutator { return game.NoMutator }
	// No daily jobs either; TestDailyJobs turns them on.
	dailyJobs = func(string) []game.Job { return nil }
	// Full-size sweeps: most fight tests predate the early ramp, which
	// TestEarlyRaidsHitSofter covers.
	sweepKills = func(int) int { return 10 }
	// The next raid boss arrives at once; TestNoRaidOverflow covers the minute.
	raidArrival = func() int64 { return 0 }
	// The wall clock for raid bosses' age; TestChatClock covers chat time.
	chatTime = false
	// No Overheat; TestOverheat covers it.
	overheatOn = false
	// Every raid kill posts; TestRaidPostsEveryFifth covers the real rule.
	game.RaidPostEvery = 1
	s, err := OpenStore(path)
	if err != nil {
		return nil, err
	}
	if err := s.testSetUp(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) testSetUp() error {
	t0 := TestEpoch
	// Test players are old hands: they've opened the page (so they're named
	// in Discord) and had their Welcome Pack. NewcomersForTest turns this off.
	if _, err := s.db.Exec(`CREATE TRIGGER test_old_hands AFTER INSERT ON users BEGIN
		UPDATE users SET joined = 1, welcomed = 1 WHERE id = NEW.id; END`); err != nil {
		return err
	}
	// The first raid boss spawned at t0, when test hits land.
	if _, err := s.db.Exec(`UPDATE raids SET started = ?, clock_start = ? WHERE idx = 0`, t0.Unix(), t0.Unix()); err != nil {
		return err
	}
	return setChatClock(s.db, t0.Unix(), t0.Unix())
}

// NewcomersForTest makes players arrive as they really do in a store from
// OpenTest: not joined, no Welcome Pack yet.
func (s *Store) NewcomersForTest() error {
	_, err := s.db.Exec(`DROP TRIGGER test_old_hands`)
	return err
}

// GiveForTest adds an item to a player's bag (making the player "Name
// <user>" if they're new) and returns its ID.
func (s *Store) GiveForTest(user string, it game.Item) (int64, error) {
	if err := s.TouchUser(user, "Name "+user); err != nil {
		return 0, err
	}
	return addItem(s.db, user, it, "test", TestEpoch)
}

// AddEventForTest records an event, as a boss attack or knockout would
// (post: whether Evelyn's /news poster should post it).
func (s *Store) AddEventForTest(kind, text string, post bool, at time.Time) error {
	return addEvent(s.db, kind, text, post, at)
}
