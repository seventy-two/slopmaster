package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExpected(t *testing.T) {
	plain := Loadout{}
	assert.InDelta(t, 0.95+0.05*2, Expected(plain), 1e-9, "base crits only")
	poison := Loadout{PoisonPct: 100}
	assert.InDelta(t, 2*Expected(plain), Expected(poison), 1e-9)
	mega := Loadout{EchoPct: 50, MegaEcho: true}
	some := Loadout{EchoPct: 50}
	assert.Greater(t, Expected(mega), Expected(some))
	chain := Loadout{ChainCrit: true}
	assert.InDelta(t, 0.95+0.05*2*2.5, Expected(chain), 1e-9)
	w := &Weapon{Level: 2, Identified: true}
	assert.InDelta(t, w.DPC(11)*1.05, w.AllIn(11), 1e-9)
}
