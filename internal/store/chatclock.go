package store

import (
	"fmt"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// chatTime says whether raid bosses age on chat time (R1). A seam: most
// tests predate it and use the wall clock; TestChatClock turns it on.
var chatTime = true

// chatClock is the chat clock (seconds) at a moment, and when the last
// message from a person was.
func chatClock(q querier, at time.Time) (now, last int64, err error) {
	v, ok, err := getMeta(q, "chat_clock")
	if err != nil {
		return 0, 0, err
	}
	if !ok { // never set: the wall clock
		return at.Unix(), at.Unix(), nil
	}
	var clock int64
	if _, err := fmt.Sscanf(v, "%d,%d", &clock, &last); err != nil {
		return 0, 0, fmt.Errorf("meta chat_clock %q: %w", v, err)
	}
	return game.ChatClock(clock, last, at.Unix()), last, nil
}

func setChatClock(q querier, clock, last int64) error {
	return setMeta(q, "chat_clock", fmt.Sprintf("%d,%d", clock, last))
}

// tickChatClock moves the chat clock on for a message from a person at a
// moment: by the gap since the last one, ChatGapSecs at most.
func tickChatClock(q querier, at time.Time) error {
	clock, last, err := chatClock(q, at)
	if err != nil || at.Unix() <= last {
		return err
	}
	return setChatClock(q, clock, at.Unix())
}
