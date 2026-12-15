//go:build !packedassets

package gateway

import _ "embed"

// chatDemoZip is the release's zip as published. A release build embeds
// it packed instead (chatpage_packed.go).
//
//go:embed chatpage/chat-demo-v0.1.1.zip
var chatDemoZip []byte
