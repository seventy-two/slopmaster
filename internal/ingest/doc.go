// Package ingest reads evelyn's JSON message log (one message per line)
// into hits, and counts how many characters a message is worth: links,
// uploads and stickers count a fixed amount, mentions and custom emoji
// nothing, spam and long messages a little, walls of text nothing at all.
//
// chars.go is the counting; flood.go drops spam (bare numbers, repeats and
// too many messages at once); log.go reads the log from a Cursor.
package ingest
