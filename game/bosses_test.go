package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLadderGrows(t *testing.T) {
	prev := int64(0)
	for n := 0; n < 30; n++ {
		b := Ladder(n, WallStart)
		assert.Greater(t, b.HP, prev, "boss %d", n)
		assert.NotEmpty(t, b.Name)
		prev = b.HP
	}
	assert.Equal(t, "Boss 11", Ladder(10, WallStart).Name)
	assert.Equal(t, int64(200), Ladder(0, WallStart).HP, "boss 1")
	assert.Equal(t, int64(273), Ladder(9, WallStart).HP, "boss 10: the wall")
	assert.Equal(t, int64(2380), Ladder(19, WallStart).HP, "boss 20: ten past the wall")
	assert.Equal(t, int64(385), Ladder(19, Wall(5)).HP, "boss 20 after five raid kills")
}

func TestRaidNames(t *testing.T) {
	assert.Equal(t, "Raid boss 3", Raid(2).Name)
}

func TestRoundHP(t *testing.T) {
	assert.Equal(t, int64(12000), roundHP(12345))
	assert.Equal(t, int64(99), roundHP(99.4))
	assert.Equal(t, int64(150), roundHP(149.6))
}

func TestRaidSize(t *testing.T) {
	for n := range 20 {
		assert.Equal(t, int64(RaidBaseHP), Raid(n).HP, "every raid boss starts from the base")
	}
	assert.Equal(t, int64(2*RaidBaseHP), Raid(0).Scaled(2).HP)
	assert.Equal(t, Raid(0).HP, Raid(0).Scaled(0).HP)
	h := int64(3600)
	// T5's table (with T7's 1.1 on target).
	assert.Equal(t, RaidSizeMax, NextRaidSize(60, 1), "dead in a minute: x2 (R3)")
	assert.Equal(t, RaidSizeMax, NextRaidSize(30*60, 1), "dead in half an hour: x2")
	assert.Equal(t, RaidSizeMax, NextRaidSize(90*60, 1), "x2.57 is held to x2")
	assert.InDelta(t, 1.1*3.5/2.5, NextRaidSize(2*h+h/2, 1), 1e-9)
	assert.InDelta(t, 1.1*1.5*3.5/3.5, NextRaidSize(3*h+h/2, 1.5), 1e-9, "a Mega killed on target: its damage counts 1.5 plain bosses (R3)")
	assert.Equal(t, RaidSizeMax, NextRaidSize(3*h+h/2, 2), "a Mecha killed on target: x2.2, held to x2")
	assert.InDelta(t, 1.1, NextRaidSize(3*h+h/2, 1), 1e-9, "on target")
	assert.InDelta(t, 1.1*0.8, NextRaidSize(3*h+h/2, 0.8), 1e-9, "on target but 80% done: it shrinks (B4)")
	assert.InDelta(t, 1.1*0.6*3.5/4, NextRaidSize(5*h, 0.6), 1e-9, "tired out: four hours at most")
	assert.Equal(t, RaidSizeMin, NextRaidSize(5*h, 0.28), "tired out 28% done: x0.27 is held to x0.5")
	assert.Equal(t, RaidSizeMin, NextRaidSize(10*h, 0), "nobody played: a half (R3)")
	assert.Equal(t, 0.5, RaidSizeMin)
	assert.Equal(t, 2.0, RaidSizeMax)
	assert.Equal(t, RaidSizeMax, NextRaidSize(-5, 1), "a clock skew counts as quick")
}

// TestFatigue: a raid boss keeps all its HP to 3 hours old, loses it evenly
// to 4, then has none (at least 1 HP).
func TestFatigue(t *testing.T) {
	h := int64(3600)
	assert.Equal(t, 1.0, Fatigue(0))
	assert.Equal(t, 1.0, Fatigue(3*h))
	assert.InDelta(t, 0.5, Fatigue(3*h+h/2), 1e-9)
	assert.Equal(t, 0.0, Fatigue(4*h))
	assert.Equal(t, 0.0, Fatigue(40*h))
	b := Boss{HP: 1000}
	assert.Equal(t, int64(1000), b.Tired(h).HP)
	assert.Equal(t, int64(500), b.Tired(3*h+h/2).HP)
	assert.Equal(t, int64(1), b.Tired(5*h).HP)
}

// TestWall: up to the wall each ladder boss is LadderRate tougher than the
// last, past it WallRate times that; raid kills move the wall.
func TestWall(t *testing.T) {
	assert.Equal(t, WallStart, Wall(0))
	assert.Equal(t, WallStart+3*WallPerRaid, Wall(3))
	assert.Equal(t, int64(LadderBaseHP), LadderHP(1, Wall(0)))
	for b := 2; b <= 60; b++ {
		ratio := float64(LadderHP(b, 10)) / float64(LadderHP(b-1, 10))
		want := LadderRate
		if b > 10 {
			want *= WallRate
		}
		assert.InDelta(t, want, ratio, 0.01, "boss %d", b)
	}
	assert.Less(t, LadderHP(30, Wall(5)), LadderHP(30, Wall(0)), "a moved wall makes bosses cheaper")
	assert.Equal(t, LadderHP(12, 10), Ladder(11, 10).HP)
	assert.Equal(t, int64(HPCap), LadderHP(100000, 10), "capped")
}

func TestRaidOutcomes(t *testing.T) {
	assert.Equal(t, Killed, OutcomeOf(1))
	assert.Equal(t, Killed, OutcomeOf(0.6))
	assert.Equal(t, Wounded, OutcomeOf(0.59))
	assert.Equal(t, Wounded, OutcomeOf(0.3))
	assert.Equal(t, Escaped, OutcomeOf(0.29))
	assert.Equal(t, int64(1250), Killed.XP(1250, 0.7))
	assert.Equal(t, int64(625), Wounded.XP(1250, 0.4))
	assert.Equal(t, int64(125), Escaped.XP(1250, 0.1))
	assert.Equal(t, int64(0), Escaped.XP(1250, 0))
	assert.Equal(t, 2, Killed.WallMove())
	assert.Equal(t, 1, Wounded.WallMove())
	assert.Equal(t, 0, Escaped.WallMove())
}

func TestArenaIsAQuarter(t *testing.T) {
	b := Boss{HP: 1_000_000}
	assert.EqualValues(t, 250_000, b.Mutated(Arena).HP)
	assert.EqualValues(t, 1_000_000, b.Mutated(Instagib).HP)
}
