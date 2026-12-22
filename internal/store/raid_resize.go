package store

import "strconv"

// The raid boss's size got away (22 Dec 2026, the user): the minimum hit and
// the poison on it grew with the boss, so 21 of 23 kills doubled the next one.
// Migration 41 leaves the size the next boss should be in this meta key. Until
// the boss that was up dies, it's fought by the old minimum.
const raidResizeKey = "raid_resize"

// raidResizing says whether the boss that's up is the last of the old sizes.
func raidResizing(q querier) (bool, error) {
	_, ok, err := getMeta(q, raidResizeKey)
	return ok, err
}

// takeRaidResize is the size waiting for the next raid boss (0 for none), once.
func takeRaidResize(q querier) (float64, error) {
	v, ok, err := getMeta(q, raidResizeKey)
	if err != nil || !ok {
		return 0, err
	}
	if _, err := q.Exec(`DELETE FROM meta WHERE key = ?`, raidResizeKey); err != nil {
		return 0, err
	}
	return strconv.ParseFloat(v, 64)
}
