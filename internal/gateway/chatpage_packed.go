//go:build packedassets

package gateway

import _ "embed"

// chatDemoZip is the release's zip as build/chatpack writes it: its text
// as Zstandard, less the KaTeX .woff and .ttf fonts no browser asks for
// beside their .woff2, 0.6MB of every download. The Makefile's
// assets-pack makes it; it is not kept in git.
//
//go:embed chatpage/chat-demo.packed.zip
var chatDemoZip []byte
