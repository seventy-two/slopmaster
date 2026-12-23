package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/seventy-two/slopmaster/game"
)

//go:embed setups.json
var builtIn []byte

// Setup is one gun, with what runs beside it, to try on the tapes.
type Setup struct {
	Group string `json:"group"`
	Name  string `json:"name"`
	// From names an earlier setup to start from: this one's fields change it.
	From string `json:"from,omitempty"`
	Attr string `json:"attr,omitempty"`
	// PowerUps are Things keys, "crit*4" for four. With From they're added
	// to its own; Without takes some out first ("all": every one).
	PowerUps []string `json:"powerups,omitempty"`
	Without  []string `json:"without,omitempty"`
	Uniques  []string `json:"uniques,omitempty"`
	Running  []string `json:"running,omitempty"` // artefacts, up the whole time
	Grid     []int    `json:"grid,omitempty"`    // Slop Grid nodes
}

// loadSetups reads the setups (the built-in ones without a path) and works
// out each From.
func loadSetups(path string) ([]Setup, error) {
	b := builtIn
	if path != "" {
		var err error
		if b, err = os.ReadFile(path); err != nil {
			return nil, err
		}
	}
	var all []Setup
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	done := map[string]Setup{}
	for i := range all {
		s := &all[i]
		s.PowerUps = spread(s.PowerUps)
		if s.From != "" {
			f, ok := done[s.From]
			if !ok {
				return nil, fmt.Errorf("%s: no earlier setup %q", s.Name, s.From)
			}
			ups := slices.Clone(f.PowerUps)
			for _, x := range spread(s.Without) {
				if x == "all" {
					ups = nil
				} else if at := slices.Index(ups, x); at >= 0 {
					ups = slices.Delete(ups, at, at+1)
				} else {
					return nil, fmt.Errorf("%s: %s has no %s to leave out", s.Name, s.From, x)
				}
			}
			s.PowerUps = append(ups, s.PowerUps...)
			switch s.Attr {
			case "":
				s.Attr = f.Attr
			case "none":
				s.Attr = ""
			}
			if s.Uniques == nil {
				s.Uniques = f.Uniques
			}
			s.Running = append(slices.Clone(f.Running), s.Running...)
			if s.Grid == nil {
				s.Grid = f.Grid
			}
		}
		if _, ok := done[s.Name]; ok {
			return nil, fmt.Errorf("two setups called %q", s.Name)
		}
		if _, err := s.gun(1); err != nil {
			return nil, fmt.Errorf("%s: %w", s.Name, err)
		}
		done[s.Name] = *s
	}
	return all, nil
}

// spread turns "crit*3" into three crits.
func spread(in []string) (out []string) {
	for _, x := range in {
		id, times, ok := strings.Cut(x, "*")
		n := 1
		if ok {
			n, _ = strconv.Atoi(times)
		}
		for range n {
			out = append(out, id)
		}
	}
	return out
}

// gun is the setup's weapon, an Ultimate +10 with every slot open, checked
// against the game's own rules for what fits.
func (s Setup) gun(tier int) (game.Item, error) {
	w := &game.Weapon{Gun: "Shotgun", Level: 10, Attr: game.Attr(s.Attr), Power: true, Slots: game.MaxSlots, Identified: true, Tier: tier}
	for _, p := range s.PowerUps {
		if ok, why := game.CanSlot(w, p); !ok {
			return game.Item{}, fmt.Errorf("%s: %s", p, why)
		}
		w.PowerUps = append(w.PowerUps, p)
	}
	if most := game.UniqueCount(game.Ultimate); len(s.Uniques) > most {
		return game.Item{}, fmt.Errorf("%d special effects, at most %d", len(s.Uniques), most)
	}
	for _, u := range s.Uniques {
		if _, ok := game.Uniques[u]; !ok {
			return game.Item{}, fmt.Errorf("no special effect %q", u)
		}
		w.Uniques = append(w.Uniques, u)
	}
	for _, a := range s.Running {
		if t := game.Things[a]; t.Kind != game.KindArtefact {
			return game.Item{}, fmt.Errorf("no artefact %q", a)
		}
	}
	return game.Item{Kind: game.KindWeapon, Rarity: game.Ultimate, Weapon: w}, nil
}

// rarity is how hard the power-ups are to come by: how many random power-up
// drops it takes on average to see each one, added up.
func (s Setup) rarity() float64 {
	n := 0.0
	for _, o := range game.PowerUpOdds() {
		for _, p := range s.PowerUps {
			if p == o.ID {
				n += 1 / o.P
			}
		}
	}
	return n
}
