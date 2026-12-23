package wiki

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	codeSpan = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`")
	liveBit  = regexp.MustCompile(`\{\{([^}]+)\}\}`)
	pageLink = regexp.MustCompile(`\[\[([^\]|]+)(\|[^\]]+)?\]\]`)
)

// TestPages: every ready-made page is complete, and every live number, item
// and link in it leads somewhere.
func TestPages(t *testing.T) {
	bits := AllBits()
	files, err := os.ReadDir("pages")
	require.NoError(t, err)
	assert.Len(t, files, len(BuiltIn), "every page file is in order")
	sprite := func(p Page, id string) {
		_, err := os.Stat("../../web/sprites/items/" + id + ".png")
		assert.NoError(t, err, "%s: no picture for %s", p.Slug, id)
	}
	for _, p := range BuiltIn {
		assert.NotEmpty(t, p.Title, p.Slug)
		assert.True(t, p.Summary != "" && len([]rune(p.Summary)) <= 160, "%s: summary", p.Slug)
		assert.Contains(t, Groups, p.Group, p.Slug)
		sprite(p, p.Icon)
		all := []string{p.Body}
		if p.Slug == "editing" { // it shows the formatting itself
			all[0] = codeSpan.ReplaceAllString(p.Body, "")
		}
		for _, m := range liveBit.FindAllStringSubmatch(all[0], -1) {
			kind, rest, _ := strings.Cut(m[1], " ")
			switch {
			case kind == "table":
				assert.Contains(t, bits.Tables, rest, p.Slug)
			case kind == "item" || kind == "icon" || kind == "cards":
				for _, id := range strings.Fields(rest) {
					assert.Contains(t, bits.Items, id, p.Slug)
					sprite(p, id)
				}
			default:
				assert.Contains(t, bits.Values, m[1], p.Slug)
			}
		}
		for _, m := range pageLink.FindAllStringSubmatch(all[0], -1) {
			_, ok := Find(m[1])
			assert.True(t, ok, "%s links to %s", p.Slug, m[1])
		}
	}
}

// TestTables: the tables pages name are looked up in Help by place, so a
// block added there could swap one for another unseen.
func TestTables(t *testing.T) {
	first := map[string]string{
		"attributes": "Attribute", "power-ups": "Power-up", "vorpals": "", "artefacts": "Artefact", "ladder": "Ladder boss",
		"variants": "Variant", "raid endings": "You took off", "rarities": "Rarity", "extras": "Extra", "weapon prices": "Weapon rarity",
		"shop": "Shop", "melting pot": "Power-up points", "weapon pot points": "Weapon rarity", "grid nodes": "Node", "grid abilities": "Ability",
	}
	b := AllBits().Tables
	for name, col := range first {
		if assert.NotEmpty(t, b[name].Cols, name) {
			assert.Equal(t, col, b[name].Cols[0], name)
		}
	}
	has := func(name, start string) {
		assert.True(t, slices.ContainsFunc(b[name].Items, func(s string) bool { return strings.HasPrefix(s, start) }), name)
	}
	has("special effects", "Double Tap: ")
	has("mutators", "Instagib: ")
	has("classes", "Gunner: ")
	assert.Len(t, b, len(first)+3)
}
