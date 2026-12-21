package ingest

import (
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MaxChars caps one message's damage at Discord's own message limit.
const MaxChars = 2000

// MaxLines is the most lines a message can have and still count. Longer ones
// are almost always pasted walls of AI-written text, so they do nothing.
const MaxLines = 4

// MaxMessageChars is the most characters (as CountChars counts them) a
// message can have and still count; a longer one does nothing. In #idiots
// 99% of messages are under 130 and only 0.3% over 300: pastes.
const MaxMessageChars = 300

// Characters past SoftChars in one message count SoftRate each (Season 2,
// S13): ordinary chat is short, and long pastes swung Season 1. A
// 300-character message counts as 165.
const (
	SoftChars = 120
	SoftRate  = 0.25
)

// Softened is a message's count with the part past SoftChars cut down.
func Softened(chars int) int {
	if chars <= SoftChars {
		return chars
	}
	return SoftChars + int(float64(chars-SoftChars)*SoftRate)
}

// Lines is how many lines a message has, blank ones between paragraphs
// included (leading and trailing blank lines aren't).
//
// Lines inside a code block don't count (15 Dec 2026, the user): a table in
// ``` (a bot's stock prices) is many short lines, not a wall of text. The
// character limit still applies to it.
func Lines(content string) int {
	t := strings.Trim(codeBlockRE.ReplaceAllString(content, " "), "\r\n \t")
	if t == "" {
		return 0
	}
	return strings.Count(t, "\n") + 1
}

// Voice ticks (11 Dec 2026, the user's design): time talking in a voice
// channel with at least one other person (both unmuted and undeafened)
// deals VoicePerHour damage an hour, before the weapon, as plain hits.
const (
	VoicePerHour = 500 // halved from 1,000 on 12 Dec 2026 (the user's ask)
	// VoiceMaxSeconds is the most one tick counts (evelyn caps it too).
	VoiceMaxSeconds = 300
)

// VoiceChars is how many characters a voice tick of secs counts as.
func VoiceChars(secs int) int {
	return int(math.Round(float64(min(secs, VoiceMaxSeconds)) * VoicePerHour / 3600))
}

var (
	urlRE       = regexp.MustCompile(`https?://\S+`)
	discordRE   = regexp.MustCompile(`<(?:a?:\w+:\d+|@[!&]?\d+|#\d+|t:\d+(?::\w)?)>`)
	spaceRE     = regexp.MustCompile(`\s+`)
	ansiRE      = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	fenceRE     = regexp.MustCompile("```[A-Za-z0-9_+-]*")
	codeBlockRE = regexp.MustCompile("(?s)```.*?```")
)

// MediaChars is what each link, upload (image, video, file) or sticker is
// worth, in characters.
const MediaChars = 15

// MessageChars is how many characters a message counts as: its text (see
// CountChars) plus MediaChars for each link, upload and sticker.
func MessageChars(content string, attachments, stickers int) int {
	media := len(urlRE.FindAllString(content, -1)) + max(0, attachments) + max(0, stickers)
	return CountChars(content) + MediaChars*media
}

// Spam (17 Dec 2026, the user): text repeated over and over ("aaaa…",
// "noodlenoodle…", "!!!!…") counts only its first RepeatKeep copies. A
// repeated piece can be up to RepeatPeriod characters long.
const (
	RepeatKeep   = 3
	RepeatPeriod = 12
)

// collapseRepeats cuts any piece of text repeated more than RepeatKeep times
// in a row down to RepeatKeep copies: "aaaaaa" is "aaa", "hahahahaha" is
// "hahaha", "fuck you !!!!!!" is "fuck you !!!".
func collapseRepeats(s string) string {
	r := []rune(s)
	out := make([]rune, 0, len(r))
	for i := 0; i < len(r); {
		bestP, bestN := 0, 0
		for p := 1; p <= RepeatPeriod && i+p*(RepeatKeep+1) <= len(r); p++ {
			n := 1
			for i+(n+1)*p <= len(r) && equalRunes(r[i+n*p:i+(n+1)*p], r[i:i+p]) {
				n++
			}
			if n > RepeatKeep && n*p > bestN*bestP {
				bestP, bestN = p, n
			}
		}
		if bestP == 0 {
			out = append(out, r[i])
			i++
			continue
		}
		for k := 0; k < RepeatKeep; k++ {
			out = append(out, r[i:i+bestP]...)
		}
		i += bestN * bestP
	}
	return string(out)
}

func equalRunes(a, b []rune) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// CountChars is how many characters of a message's text count: links,
// custom emoji, mentions and timestamps don't (links are counted apart, in
// MessageChars), runs of spaces or newlines count as one, and text repeated
// over and over counts only three times (see collapseRepeats).
func CountChars(content string) int {
	// Terminal colour codes (```ansi blocks) and code fences are invisible.
	s := ansiRE.ReplaceAllString(content, "")
	s = fenceRE.ReplaceAllString(s, " ")
	s = urlRE.ReplaceAllString(s, " ")
	s = discordRE.ReplaceAllString(s, " ")
	s = strings.TrimSpace(spaceRE.ReplaceAllString(s, " "))
	if len(s) > 4*MaxChars {
		s = s[:4*MaxChars] // longer than ever counts; keep the scan cheap
	}
	return min(utf8.RuneCountInString(collapseRepeats(s)), MaxChars)
}
