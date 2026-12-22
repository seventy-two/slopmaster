package ingest

import (
	"regexp"
	"strings"
	"time"
)

// Message spam (22 Dec 2026, the user). Every message has its own chance at
// loot and a Vorpal however short it is, so counting to 300 one message at a
// time paid better than talking. A person's message does nothing when it is:
//
//   - only a number (numbersOnly);
//   - the same as one they sent in the last RepeatWindow;
//   - past FloodMinute messages in a minute, or FloodTen in ten. What's over
//     the limit still fills it, so a flood counts for nothing until it slows.
//
// In 20,000 real messages the limits caught 1 in 1,000 of the chattiest
// player's. Bots are left alone: they answer people, and fast.
const (
	RepeatWindow = 2 * time.Minute
	FloodMinute  = 20
	FloodTen     = 90
	floodWindow  = 10 * time.Minute
)

// primeBytes is how much of the log before the cursor is read back at start,
// so a restart doesn't forget who was flooding: well over ten minutes of chat.
const primeBytes = 256 << 10

var numbersRE = regexp.MustCompile(`^[\d\s.,#+\-/()*!?]*\d[\d\s.,#+\-/()*!?]*$`)

// numbersOnly says whether a message is nothing but a number ("151", "#12!").
// Mentions are taken out first; links are not, so a link is never a number.
func numbersOnly(content string) bool {
	return numbersRE.MatchString(strings.TrimSpace(discordRE.ReplaceAllString(content, " ")))
}

// repeatKey is a message's text as repeats are compared: case, spacing and
// drawn-out letters ("nnnnn", "nnnnnnn") make no difference.
func repeatKey(content string) string {
	if len(content) > 4*MaxChars {
		content = content[:4*MaxChars]
	}
	return collapseRepeats(strings.ToLower(strings.TrimSpace(spaceRE.ReplaceAllString(content, " "))))
}

// sent is a message the flood guard has judged.
type sent struct {
	id     uint64
	at     time.Time
	key    string // "" for an upload or sticker, which is never a repeat
	repeat bool
	ok     bool
}

// flood remembers each person's last ten minutes of messages.
type flood map[string][]sent

// ok judges a message. Asking again about one already judged (the log read
// again after an error) gives the same answer.
func (f flood) ok(user string, id uint64, at time.Time, key string) bool {
	kept := f[user][:0]
	s := sent{id: id, at: at, key: key}
	minute, ten := 1, 1 // with this one
	for _, p := range f[user] {
		if p.id == id {
			return p.ok
		}
	}
	for _, p := range f[user] {
		age := at.Sub(p.at).Abs() // the log can be slightly out of order
		if age >= floodWindow {
			continue
		}
		kept = append(kept, p)
		if key != "" && p.key == key && age < RepeatWindow {
			s.repeat = true
		}
		if p.repeat {
			continue // did nothing, so it takes no room
		}
		ten++
		if age < time.Minute {
			minute++
		}
	}
	s.ok = !s.repeat && minute <= FloodMinute && ten <= FloodTen
	f[user] = append(kept, s)
	return s.ok
}
