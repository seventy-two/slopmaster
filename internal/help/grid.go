package help

import (
	"fmt"

	"github.com/seventy-two/slopmaster/game"
)

// helpGrid explains the Slop Grid.
func helpGrid() Section {
	stats := [][]string{}
	for _, s := range game.GridStats {
		per := func(m float64) string { return fmt.Sprintf("%+g%s", s.Per*m, s.Unit) }
		stats = append(stats, []string{s.Name, per(1), per(2)})
	}
	abilities := [][]string{}
	for _, a := range game.GridAbilities {
		lock := ""
		if a.Big {
			lock = "Yes"
		}
		abilities = append(abilities, []string{a.Name, a.Text, lock})
	}
	return Section{ID: "slop-grid", Title: "The Slop Grid", Blocks: []Block{
		P("The Grid tab is one big board that everyone walks together, picking up small bonuses and named abilities. You pick a class first. That's only where you start: every path joins up."),
		List(
			"Steps: you get one a level, and the levels you already have count. Each new node costs a step.",
			"Free to walk: buds, starting points and nodes you already own.",
			"Moving: press a node to see the way there and what it costs, then press Walk here.",
			"Locks: open with a Key Sphere, and stay open for you.",
			fmt.Sprintf("Key Spheres: come from Mecha, Nuclear and Void raid bosses. Everyone who hit her gets one, however little damage they did, as long as at least %s of her was done. After a Mega, each of you has a %s chance of one. Ordinary bosses have none.", Pct(game.WoundedShare), Pct(game.MegaSphereChance)),
			fmt.Sprintf("Starting again: a reset gives back every step and Key Sphere, and you pick a class again. Your first is free, then they cost %s slopcoin.", Commas(game.GridResetPrice)),
		),
		Table([]string{"Node", "Each", "Big ones"}, stats),
		Table([]string{"Ability", "What it does", "Behind a lock"}, abilities),
	}}
}
