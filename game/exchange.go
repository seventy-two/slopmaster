package game

// The Slop Exchange's rules: players sell power-ups to each other at a fixed
// price (the store package runs the listings).

// Listing rules.
var (
	// ListingHours are the listing lengths a seller can pick.
	ListingHours = []int{1, 6, 12, 24, 48}
)

const (
	// MaxListings is how many listings one player can have open at once.
	MaxListings = 10
	// MaxPrice caps prices, so a typo can't ask for the moon.
	MaxPrice = 10_000_000
)
