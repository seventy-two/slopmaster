package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Discord message types that are chat: ordinary messages and replies.
const (
	messageTypeDefault = 0
	messageTypeReply   = 19
	messageTypeCommand = 20 // a slash command's output
	// messageTypeVoice is evelyn's voice tick (not a Discord type): a
	// minute or so of someone talking in voice with company.
	messageTypeVoice = 1000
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

// logRecord is a line of evelyn's JSON message log.
type logRecord struct {
	ID         string    `json:"id"`
	GuildID    string    `json:"guild_id"`
	ChannelID  string    `json:"channel_id"`
	AuthorID   string    `json:"author_id"`
	AuthorName string    `json:"author_name"`
	Bot        bool      `json:"bot"`
	Type       int       `json:"type"`
	Timestamp  time.Time `json:"timestamp"`
	Content    string    `json:"content"`
	ReplyTo    string    `json:"reply_to"`
	// Uploads (images, video, files) and stickers, from evelyn's log since
	// 9 Dec 2026 (older lines don't have them).
	Attachments int `json:"attachments"`
	Stickers    int `json:"stickers"`
	// VoiceSeconds is set on voice ticks (from 11 Dec 2026).
	VoiceSeconds int `json:"voice_seconds"`
	// Slop marks Evelyn's own Slopmaster posts (from 15 Dec 2026): never chat.
	Slop bool `json:"slop"`
	// EmbedText is the text of the message's embeds (from 15 Dec 2026):
	// a bot's card replies count like chat.
	EmbedText string `json:"embed_text"`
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

// Hit is a counted chat message.
type Hit struct {
	MsgID  uint64
	UserID string
	Name   string
	Chars  int
	Reply  bool
	At     time.Time
	// Voice marks a voice tick: plain damage, without a message's crits,
	// effects, finds, poison or adrenaline.
	Voice bool
	// Bot marks a playing bot's message (Ingester.Bots).
	Bot bool
	// Shadow marks a bot's shadow of a person's message (BotShadow): it
	// plays by a person's rules (the raid's least hit) but doesn't move the
	// chat clock or count for jobs.
	Shadow bool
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

// Ingester reads new lines from evelyn's message log, keeping human chat in
// the game's channel. It remembers its place in the file and the newest
// message it has passed on, so a replaced or truncated log never counts a
// message twice.
type Ingester struct {
	Path    string
	GuildID string
	// ChannelID limits the game to one channel; "" counts the whole server.
	ChannelID string
	// Bots are the bots that play (Discord user IDs); other bots never count.
	Bots map[string]bool
}

// Cursor is where the ingester has read up to.
type Cursor struct {
	Offset int64  // bytes into the log
	LastID uint64 // newest message ID passed on
	// LastVoice is the newest voice tick passed on. Ticks have their own
	// cursor: a tick can be written just before a message Discord stamped
	// a moment earlier, which must still count.
	LastVoice uint64 `json:",omitempty"`
}

// Read returns the hits after cur and the cursor to save with them. On a
// first run (a zero cursor) it starts at the end of the log, so chat from
// before the game began doesn't count.
func (in *Ingester) Read(cur Cursor, first bool) ([]Hit, Cursor, error) {
	f, err := os.Open(in.Path)
	if os.IsNotExist(err) {
		return nil, cur, nil
	}
	if err != nil {
		return nil, cur, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, cur, err
	}
	if first {
		return nil, Cursor{Offset: info.Size(), LastID: cur.LastID}, nil
	}
	if cur.Offset > info.Size() {
		cur.Offset = 0 // replaced or truncated; LastID stops repeats
	}
	if _, err := f.Seek(cur.Offset, io.SeekStart); err != nil {
		return nil, cur, err
	}

	var hits []Hit
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			break // a line without a newline is still being written
		}
		if err != nil {
			return nil, cur, err
		}
		cur.Offset += int64(len(line))
		h, ok := in.parse(bytes.TrimSpace(line))
		if !ok {
			continue
		}
		if h.Voice {
			if h.MsgID <= cur.LastVoice {
				continue
			}
			cur.LastVoice = h.MsgID
		} else {
			if h.MsgID <= cur.LastID {
				continue
			}
			cur.LastID = h.MsgID
		}
		hits = append(hits, h)
	}
	return hits, cur, nil
}

func (in *Ingester) parse(line []byte) (Hit, bool) {
	var r logRecord
	if len(line) == 0 || json.Unmarshal(line, &r) != nil {
		return Hit{}, false
	}
	if r.GuildID != in.GuildID {
		return Hit{}, false
	}
	// Bots play only if they're on the list (Evelyn and Rosamund, 15 Dec
	// 2026, the user's ask), and Evelyn's own Slopmaster posts never count.
	if r.Bot && (!in.Bots[r.AuthorID] || r.Slop) {
		return Hit{}, false
	}
	if r.Type == messageTypeVoice {
		// Voice counts whichever channel the game's chat is in.
		id, err := strconv.ParseUint(r.ID, 10, 64)
		chars := VoiceChars(r.VoiceSeconds)
		if err != nil || chars <= 0 {
			return Hit{}, false
		}
		return Hit{MsgID: id, UserID: r.AuthorID, Name: r.AuthorName, Chars: chars, At: r.Timestamp, Voice: true}, true
	}
	if in.ChannelID != "" && r.ChannelID != in.ChannelID {
		return Hit{}, false
	}
	// A slash command's output (type 20, from the bot that ran it) counts
	// too (15 Dec 2026, the user).
	if r.Type != messageTypeDefault && r.Type != messageTypeReply && r.Type != messageTypeCommand {
		return Hit{}, false
	}
	if strings.HasPrefix(r.Content, "!") || strings.HasPrefix(r.Content, "/") {
		return Hit{}, false // bot commands
	}
	if Lines(r.Content) > MaxLines {
		return Hit{}, false // a pasted wall of text
	}
	id, err := strconv.ParseUint(r.ID, 10, 64)
	if err != nil {
		return Hit{}, false
	}
	chars := MessageChars(r.Content, r.Attachments, r.Stickers) + CountChars(r.EmbedText)
	if chars == 0 || chars > MaxMessageChars {
		return Hit{}, false // nothing to count, or a pasted wall of text
	}
	return Hit{
		MsgID:  id,
		UserID: r.AuthorID,
		Name:   r.AuthorName,
		Chars:  Softened(chars),
		Reply:  r.ReplyTo != "" || r.Type == messageTypeReply,
		At:     r.Timestamp,
		Bot:    r.Bot,
	}, true
}
