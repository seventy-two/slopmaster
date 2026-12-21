package web

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/seventy-two/slopmaster/internal/store"
)

// t0 is when test hits land (the first raid boss spawned then).
var t0 = store.TestEpoch

// openTestStore opens a fresh store for a test, set up as the store
// package's own tests have it (store.OpenTest).
func openTestStore(t *testing.T) *store.Store {
	s, err := store.OpenTest(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

// newcomers makes players arrive as they really do: not joined, no Welcome
// Pack yet.
func newcomers(t *testing.T, s *store.Store) {
	require.NoError(t, s.NewcomersForTest())
}

func hit(id uint64, user string, chars int) ingest.Hit {
	return ingest.Hit{MsgID: id, UserID: user, Name: "Name " + user, Chars: chars, At: t0}
}

// give adds an item to a player's bag and returns its ID.
func give(t *testing.T, s *store.Store, user string, it game.Item) int64 {
	t.Helper()
	id, err := s.GiveForTest(user, it)
	require.NoError(t, err)
	return id
}

func weapon(level int, power bool, powerUps ...string) game.Item {
	w := &game.Weapon{Gun: "Minigun", Level: level, Power: power, PowerUps: powerUps}
	if power {
		w.Slots = 5 + level
	}
	return game.Item{Kind: game.KindWeapon, Rarity: game.Heroic, Weapon: w}
}
