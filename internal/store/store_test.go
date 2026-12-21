package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGunRenames checks migration 11 swaps the guns all at once, so a gun
// renamed to another's old name isn't renamed twice.
func TestGunRenames(t *testing.T) {
	s := openTestStore(t)
	var exprs []string
	for _, r := range game.GunRenames {
		exprs = append(exprs, r[0])
	}
	for _, old := range exprs {
		var got string
		require.NoError(t, s.db.QueryRow(`SELECT `+gunRenamed("?"), "Lucky "+old+" of Power +3").Scan(&got))
		for _, r := range game.GunRenames {
			if r[0] == old {
				assert.Equal(t, "Lucky "+r[1]+" of Power +3", got)
			}
		}
	}
	// The repository's web folder, two up from this package.
	for _, g := range game.Guns {
		assert.FileExists(t, filepath.Join("../../web/sprites/guns", strings.ToLower(strings.ReplaceAll(g, " ", "-"))+".png"))
	}
}

func TestMigrationFromTheFirstSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	// The first schema had no poison table.
	a, b := strings.Index(schema, "CREATE TABLE IF NOT EXISTS poison"), strings.Index(schema, "CREATE TABLE IF NOT EXISTS sessions")
	old := schema[:a] + schema[b:]
	_, err = db.Exec(old)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO users (id, name, ladder, messages) VALUES ('dk', 'dk', 2, 11);
		INSERT INTO raid_dmg (raid, user, dmg) VALUES (0, 'dk', 400);
		INSERT INTO items (user, slot, rarity, name, affixes, source, at) VALUES ('dk', 'armour', 1, 'Common armour', '[]', 'Boss 1', 1)`)
	require.NoError(t, err)
	db.Close()

	s, err := OpenStore(path)
	require.NoError(t, err)
	defer s.Close()
	me := mine(t, s, "dk")
	require.Len(t, me.Items, 1, "old armour is gone; only the Welcome Pack (migration 16)")
	assert.Equal(t, "welcome", me.Items[0].Thing)
	assert.Equal(t, 2, me.Boss.Idx)
	assert.Equal(t, int64(400), me.Dealt)
}

func TestSessions(t *testing.T) {
	s := openTestStore(t)
	tok, err := s.NewSession("a", t0)
	require.NoError(t, err)
	u, err := s.SessionUser(tok, t0.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, "a", u)
	u, _ = s.SessionUser(tok, t0.Add(SessionLife+time.Hour))
	assert.Empty(t, u, "expired")
	u, _ = s.SessionUser("nope", t0)
	assert.Empty(t, u)
	require.NoError(t, s.EndSession(tok))
	u, _ = s.SessionUser(tok, t0)
	assert.Empty(t, u)
}
