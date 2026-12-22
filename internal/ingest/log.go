package ingest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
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

	flood flood // nil until the first Read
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
	if in.flood == nil {
		in.flood = flood{}
		if err := in.prime(f, cur.Offset); err != nil {
			return nil, cur, err
		}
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

// prime shows the flood guard the end of the log before offset.
func (in *Ingester) prime(f *os.File, offset int64) error {
	from := max(0, offset-primeBytes)
	buf := make([]byte, offset-from)
	if _, err := f.ReadAt(buf, from); err != nil && err != io.EOF {
		return err
	}
	lines := bytes.Split(buf, []byte("\n"))
	if from > 0 {
		lines = lines[1:] // most likely the end of a line
	}
	for _, l := range lines {
		in.parse(bytes.TrimSpace(l))
	}
	return nil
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
	if !r.Bot {
		upload := r.Attachments > 0 || r.Stickers > 0
		if !upload && numbersOnly(r.Content) {
			return Hit{}, false
		}
		key := ""
		if !upload {
			key = repeatKey(r.Content)
		}
		if in.flood == nil {
			in.flood = flood{}
		}
		if !in.flood.ok(r.AuthorID, id, r.Timestamp, key) {
			return Hit{}, false // spam
		}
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
