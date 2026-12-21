package help

import (
	"fmt"
	"math"
	"strings"
)

// Short writes a big number briefly: 1,234 / 45.6k / 7.89M / 1.2e+18.
func Short(n int64) string {
	f := float64(n)
	for _, u := range []struct {
		at, unit float64
		sfx      string
	}{{1e15, 1e15, "Q"}, {1e12, 1e12, "T"}, {1e9, 1e9, "B"}, {1e6, 1e6, "M"}, {1e4, 1e3, "k"}} {
		if f >= u.at {
			return fmt.Sprintf("%.3g%s", f/u.unit, u.sfx)
		}
	}
	return Commas(n)
}

// Pct writes a chance as a percentage with as many places as it needs.
func Pct(x float64) string {
	v := x * 100
	var s string
	switch {
	case v == 0:
		return "0%"
	case v >= 10:
		s = fmt.Sprintf("%.0f", v)
	case v >= 1:
		s = fmt.Sprintf("%.1f", v)
	case v >= 0.1:
		s = fmt.Sprintf("%.2f", v)
	default:
		s = fmt.Sprintf("%.3f", v)
	}
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s + "%"
}

// oneIn writes a small chance as "1 in N".
func oneIn(x float64) string { return fmt.Sprintf("1 in %s", Commas(int64(math.Round(1/x)))) }

func Commas(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
