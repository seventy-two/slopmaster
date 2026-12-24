package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoadoutOf(t *testing.T) {
	assert.Equal(t, Loadout{}, LoadoutOf(nil))
	assert.Equal(t, 60, LoadoutOf(&Weapon{Level: 3}).DamagePct, "+20% a level")
	assert.Equal(t, -20, LoadoutOf(&Weapon{Level: -2}).DamagePct, "curses stay -10% a level")
	assert.Equal(t, 30, LoadoutOf(&Weapon{Level: 3, Attr: AttrEnergy}).EnergyPct, "+10 bar a level (T3)")
	assert.InDelta(t, 190, AdrenalineCap(LoadoutOf(&Weapon{Level: 9, Attr: AttrEnergy})), 1e-9, "a Legendary Energy +9")
	assert.Equal(t, 60, LoadoutOf(&Weapon{Level: 3, Attr: AttrEnergy}).DamagePct, "and damage, like a plain weapon")
	assert.InDelta(t, 2.0, LoadoutOf(&Weapon{Level: 4, Attr: AttrLucky}).FindPct, 1e-9)
	assert.Equal(t, 25, LoadoutOf(&Weapon{Level: 5, Attr: AttrPoison}).PoisonPct)
	for _, a := range []Attr{AttrEnergy, AttrLucky, AttrPoison, AttrVampire} {
		assert.Equal(t, 60, LoadoutOf(&Weapon{Level: 3, Attr: a}).DamagePct, "%s: the level is damage too", a)
	}

	lo := LoadoutOf(&Weapon{Level: 6, Power: true, Slots: 11, PowerUps: []string{
		"damage", "damage", "damage5", "poison", "poison5", "vorpal", "lucky", "superlucky", "energy", "trophy"}})
	assert.Equal(t, 120, lo.DamagePct, "the level")
	assert.Equal(t, 10+10+50, lo.PowerDamagePct, "Damage power-ups multiply on top (R11)")
	assert.InDelta(t, 2.2*1.7, lo.GunMult(), 1e-9)
	assert.Equal(t, 40, lo.PoisonPct)
	assert.Equal(t, 1, lo.Vorpal)
	assert.InDelta(t, 4.0, lo.FindPct, 1e-9)
	assert.True(t, lo.SuperLucky)
	assert.Equal(t, 20, lo.EnergyPct)
	assert.InDelta(t, 0.25, lo.Trophy, 1e-9)
}

func TestAdrenaline(t *testing.T) {
	assert.InDelta(t, 100, AdrenalineCap(Loadout{}), 1e-9)
	assert.InDelta(t, 150, AdrenalineCap(Loadout{EnergyPct: 50}), 1e-9)
}

func TestTraitsForLoadouts(t *testing.T) {
	tr := Traits{Weak: []Trait{TraitPoison}, Resist: []Trait{TraitCrit}}
	assert.Equal(t, 0.5, tr.MultFor(TraitCrit, Loadout{}))
	assert.Equal(t, 1.0, tr.MultFor(TraitCrit, Loadout{Opportunist: true}))
	assert.Equal(t, 2.0, tr.MultFor(TraitPoison, Loadout{Opportunist: true}))
	assert.Equal(t, 2.0, tr.MultFor(TraitCrit, Loadout{Analyser: true}))
	assert.Equal(t, 2.0, tr.MultFor(TraitEcho, Loadout{Analyser: true, Weakspot: true}), "Weakspot adds nothing to Analyser")
	assert.Equal(t, 2.0, tr.MultFor(TraitPoison, Loadout{Analyser: true, Weakspot: true}), "nor on her own weakness")
	assert.Equal(t, 3.0, tr.MultFor(TraitPoison, Loadout{Weakspot: true}))
}

func TestVorpalMult(t *testing.T) {
	for _, c := range []struct{ raid, own, want float64 }{
		{1, 1, 1}, {2, 1, 2}, {1, 0.5, 0.5}, {3, 0.5, 1.5}, {0.5, 3, 1.5}, {2, 0.5, 1},
		{3, 3, 3}, {0.5, 0.5, 0.5}, // the same on both counts once
	} {
		assert.InDelta(t, c.want, VorpalMult(c.raid, c.own), 1e-9, "%g and %g", c.raid, c.own)
	}
}
