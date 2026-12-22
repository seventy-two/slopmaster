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
		P("A board of small bonuses and named abilities that everyone walks together, on the Grid tab. You pick a class first, which is only where you start: every path joins up."),
		List(
			"You get one step a level, counting the levels you already have. Each new node costs a step; buds, starting points and nodes you already own are free to walk over.",
			"Press a node to see the way there and what it costs, then Walk here to go.",
			fmt.Sprintf("Locks need a Key Sphere, and stay open. When a Mecha, Nuclear or Void raid boss is killed or gets away wounded, everyone who hit her gets one, however little damage they did. A Mega gives each person who hit her a %s chance of one. Ordinary bosses give none, and nor does one that gets away with less than %s done.", Pct(game.MegaSphereChance), Pct(game.WoundedShare)),
			fmt.Sprintf("A reset gives back every step and Key Sphere, and you pick a class again. Your first is free, then they cost %s slopcoin.", Commas(game.GridResetPrice)),
			"Healing goes by your level's own hit points, so extra max HP from the grid is a bigger cushion, not faster healing.",
		),
		Table([]string{"Node", "Each", "Big ones"}, stats),
		Table([]string{"Ability", "What it does", "Behind a lock"}, abilities),
	}}
}
