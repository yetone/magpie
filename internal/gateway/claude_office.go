package gateway

// Claude for Microsoft 365, Anthropic's add-in for Excel, Word, PowerPoint
// and Outlook (#2692), is a web page inside the Office app: every call it
// makes carries ClaudeOfficeOrigin, and is answered as any listed page's is
// (cors.go), with a gateway key.
const (
	ClaudeOfficeID     = "claude-office"
	ClaudeOfficeOrigin = "https://pivot.claude.ai"
)
