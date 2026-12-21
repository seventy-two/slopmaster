package store

import "github.com/seventy-two/slopmaster/game"

// Seams: package variables the tests swap out (see OpenTest in
// testsupport.go). The other seams live next to the code they steer:
// BotShadow (shadow.go), overheatOn and raidArrival (raid.go), chatTime
// (chatclock.go) and dailyJobs (jobs.go).

// sweepKills is how many raid kills a raid boss's sweeps count for the
// early ramp (game.SweepRamp): its index. Tests pin it to full size.
var sweepKills = func(idx int) int { return idx }

// rollTraits rolls a new boss's weaknesses and resistances (a seam: tests
// use neutral bosses unless they're testing traits).
var rollTraits = func(r game.RNG) game.Traits { return game.RollTraits(r) }

// rollMutator rolls a new raid boss's mutator (a seam: tests have none
// unless they're testing mutators).
var rollMutator = func(r game.RNG) game.Mutator { return game.RollMutator(r) }
