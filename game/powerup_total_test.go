package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPowerUpTotal(t *testing.T) {
	for id, th := range Things {
		if th.Kind != KindPowerUp {
			continue
		}
		s := PowerUpTotal(id, th.Cap)
		assert.NotEmpty(t, s, "%s has no total", id)
		assert.LessOrEqual(t, len([]rune(s)), 16, "%s: %q is too long for its line", id, s)
		assert.NotContains(t, s, "+0", id)
	}
	for _, c := range []struct {
		id   string
		n    int
		want string
	}{
		{"damage", 8, "+80%"}, {"critdmg", 3, "+150%"}, {"lucky", 2, "+2% finds"},
		{"poisonpp", 1, "80% poison"}, {"megacrit", 1, "+30%, +50% dmg"}, {"thorns", 1, "500 chars back"}, {"thorns", 3, "1,500 chars back"},
		{"energy", 5, "+100 bar"}, {"vampire", 2, "heals 40%"}, {"crit", 5, "+20% chance"},
	} {
		assert.Equal(t, c.want, PowerUpTotal(c.id, c.n), c.id)
	}
}
