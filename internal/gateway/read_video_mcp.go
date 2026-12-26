package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/uncpath"
	"github.com/yetone/magpie/internal/videoread"
)

// read_video, beside analyze_image on the image recognition server, hands
// an agent's own model a video as what it can take: still frames, each
// under its number and time, and the sound as WAV (kakzyanaba, gpt666666
// and hohopat1 on X, #9958, #10080, #10156: ChatGPT takes no video from
// Codex, and a video dropped into Codex reaches the model as a path). No
// model of magpie's looks at it, so it works with image recognition off.
//
// It reads a file of this computer into a conversation, so it is given to
// this computer's own agents alone (videoRefusal, HubVideoRefusal). The
// path is the one the model passes as an argument: magpie never looks for
// one in a prompt.

const readVideoTool = "read_video"

var readVideoSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"path": map[string]any{
			"type":        "string",
			"description": "The absolute path to a video file on this computer (MP4, MOV, MKV, WebM or AVI). Not a URL.",
		},
		"start": map[string]any{
			"type":        "number",
			"description": "Where to start, in seconds from the beginning of the video. Default: its beginning.",
		},
		"end": map[string]any{
			"type":        "number",
			"description": "Where to stop, in seconds from the beginning of the video. Default: its end.",
		},
		"fps": map[string]any{
			"type":        "number",
			"description": fmt.Sprintf("Frames to take a second. Default: 1, or fewer so that %d frames cover the whole range. For fast motion ask a short range at a high rate, e.g. start 12, end 13, fps 20.", videoread.MaxFrames),
		},
	},
	"required": []string{"path"},
}

func readVideoSpec() map[string]any {
	return map[string]any{
		"name":  readVideoTool,
		"title": "Read video",
		"description": fmt.Sprintf("Shows you a video file on this computer: still frames, each labelled with its number and its time in the video, then the sound as WAV audio, as content blocks in that order (a script that calls it passes on each text, image and audio block as it is, not as text). Use it when you are asked about a video and have its path, e.g. one dropped into the chat. "+
			"One call looks at no more than %d times of the video and %.0f seconds of its sound, and says what it covered: look at the whole video first, then call again with start, end and a higher fps for the part that matters. A frame that shows the same as the one before it isn't given again; that one's label says until when.", videoread.MaxFrames, videoread.MaxSound),
		"inputSchema": readVideoSchema,
		"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
	}
}

const (
	videoAway = "read_video reads a file only for an agent on the computer magpie runs on"
	videoPage = "read_video reads no file for a web page"
	videoHeld = "this gateway key is held to some models, accounts or a spend limit, so read_video reads no file of this computer for it"
)

// videoRefusal is why r's caller isn't given read_video: "" for an agent
// on this computer, by magpie's own key or one held to nothing.
func videoRefusal(r *http.Request) string {
	switch {
	case !local(r):
		return videoAway
	case hubFromPage(r):
		return videoPage
	}
	return videoKeyRefusal(r.Context())
}

func videoKeyRefusal(ctx context.Context) string {
	if nativeHeld(access.Caller(ctx)) {
		return videoHeld
	}
	return ""
}

// HubVideoRefusal is videoRefusal for a call the MCP router makes for the
// request of ctx: the program it runs asks as this computer's own, so the
// router judges who asked it. A ctx that doesn't say who (an artifact
// page's call) is refused.
func HubVideoRefusal(ctx context.Context) string {
	v, ok := ctx.Value(hubVisitorKey{}).(HubVisitor)
	switch {
	case !ok:
		return videoPage
	case v.Away:
		return videoAway + ", and none for a web page"
	}
	return videoKeyRefusal(ctx)
}

// HeldFromVideo is why the MCP message body, sent to the image recognition
// server magpie runs for r's agent at /mcp/run/, isn't passed on: that
// program too asks as this computer's own, whatever key r came with. From
// a refused caller no message that says the tool's name anywhere is: it is
// read again on its way, and {"name":…,"Name":…} needn't read the same.
// Nor is one that can't be read to its end: numbers are kept as written,
// or 1e999, which no float64 holds, would end the reading before the name.
func HeldFromVideo(r *http.Request, body []byte) string {
	why := videoRefusal(r)
	if why == "" {
		return ""
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return ""
		}
		if err != nil {
			return why
		}
		if s, ok := tok.(string); ok && s == readVideoTool {
			return why
		}
	}
}

// IsReadVideo is whether tool, at magpie's own route, is read_video.
func IsReadVideo(route, tool string) bool { return route == VisionMCPPath && tool == readVideoTool }

// readVideoArgs are the tool's arguments, a null one as if left out.
type readVideoArgs struct {
	Path  string   `json:"path"`
	Start *float64 `json:"start"`
	End   *float64 `json:"end"`
	FPS   *float64 `json:"fps"`
}

func readVideoRun(r *http.Request, a readVideoArgs) (map[string]any, error) {
	// before anything is said of the path: whether a file is there is not
	// a refused caller's to know
	if why := videoRefusal(r); why != "" {
		return nil, searchMCPError(why)
	}
	path, err := videoPath(a.Path)
	if err != nil {
		return nil, err
	}
	c, err := videoread.Read(r.Context(), path, videoread.Ask{Start: a.Start, End: a.End, FPS: a.FPS})
	if err != nil {
		return nil, searchMCPError("read_video couldn't read the video: " + err.Error())
	}
	return map[string]any{"content": videoContent(c), "isError": false}, nil
}

// videoPath is the file path names.
func videoPath(path string) (string, error) {
	switch {
	case strings.TrimSpace(path) == "":
		return "", searchMCPError("read_video needs path: the absolute path to a video file on this computer")
	case strings.Contains(path, "://"), strings.HasPrefix(strings.ToLower(path), "data:"):
		return "", searchMCPError("read_video takes the absolute path to a video file on this computer, not a URL")
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	if foreignPath(runtime.GOOS, path) {
		return "", searchMCPError("read_video reads files only of the computer magpie runs on, and " + path + " is a path of another system than that computer's")
	}
	if !filepath.IsAbs(path) {
		return "", searchMCPError("read_video takes an absolute path (magpie doesn't know your working folder): " + path + " isn't one")
	}
	if why := uncpath.Refusal(path); why != "" {
		return "", searchMCPError("read_video " + why)
	}
	return path, nil
}

// foreignPath is whether path is a whole one, but on another system than
// goos: an agent in WSL or in a container, or one whose requests come
// through a tunnel, has files of its own.
func foreignPath(goos, path string) bool {
	if goos == "windows" {
		// //server/share is Windows' own: a share's, or WSL's
		return strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//")
	}
	drive := len(path) > 2 && path[1] == ':' && (path[2] == '\\' || path[2] == '/')
	return drive || strings.HasPrefix(path, `\\`)
}

// videoContent is c as a tool result's blocks: what was read, each frame
// under its number and time, then the sound. The numbers hold when an API
// takes the pictures only after all the text. There is no
// structuredContent: Codex gives its model that alone when it is there.
func videoContent(c *videoread.Clip) []any {
	text := func(s string) any { return map[string]any{"type": "text", "text": s} }
	out := []any{text(videoSays(c))}
	for i, f := range c.Frames {
		label := fmt.Sprintf("Frame %d: %s", i+1, videoTime(f.At))
		if f.Still > 0 {
			label += ", still the same at " + videoTime(f.Still)
		}
		out = append(out, text(label),
			map[string]any{"type": "image", "mimeType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(f.JPEG)})
	}
	if len(c.WAV) > 0 {
		out = append(out, text(fmt.Sprintf("Sound: %s to %s", videoTime(c.Got.From), videoTime(c.SoundTo))),
			map[string]any{"type": "audio", "mimeType": "audio/wav", "data": base64.StdEncoding.EncodeToString(c.WAV)})
	}
	return out
}

func videoTime(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) + " s" }

// videoArg is v as an argument is written.
func videoArg(v float64) string {
	s := strings.TrimRight(strconv.FormatFloat(v, 'f', 3, 64), "0")
	return strings.TrimSuffix(s, ".")
}

// videoSays tells the model what it was given, what it wasn't, and how to
// ask for that.
func videoSays(c *videoread.Clip) string {
	var b strings.Builder
	say := func(f string, a ...any) { fmt.Fprintf(&b, f, a...) }
	say("The video is %s long, %dx%d", videoTime(c.Duration), c.Width, c.Height)
	if !c.HasSound {
		say(", with no sound track")
	}
	say(". Read: %s to %s at %s frames a second, %d frames. Each follows its number and the time it comes on screen.", videoTime(c.Got.From), videoTime(c.Got.To), videoArg(c.Got.FPS), len(c.Frames))
	rest := "call read_video again with start=" + videoArg(c.Got.To)
	if c.Asked.To < c.Duration {
		rest += " end=" + videoArg(c.Asked.To)
	}
	switch rest += " fps=" + videoArg(c.Asked.FPS); c.Cut {
	case videoread.CutFrames:
		say("\nThis is not all that was asked for (%s to %s): one call looks at no more than %d times of the video. For the rest, %s, or ask a lower fps.", videoTime(c.Asked.From), videoTime(c.Asked.To), videoread.MaxFrames, rest)
	case videoread.CutBytes:
		say("\nThis is not all that was asked for (%s to %s): one call returns at most %d MB. For the rest, %s.", videoTime(c.Asked.From), videoTime(c.Asked.To), videoread.MaxBytes>>20, rest)
	}
	if c.Repeated > 0 {
		say("\n%d of the times read show the same as the frame before them, which isn't given again: its label says until when.", c.Repeated)
	}
	// beside what macOS left out, as the refusal of a WebM says it
	ffmpeg := func(what string) {
		if c.NoFFmpeg {
			say(" With ffmpeg and ffprobe installed on this Mac, read_video could probably read %s: tell the user so.", what)
		}
	}
	if c.Missing > 0 {
		say("\n%d of the pictures couldn't be decoded and are left out.", c.Missing)
		ffmpeg("them")
	}
	if c.Washed {
		say("\nThe video is HDR and its colours couldn't be converted: they look paler here than they are.")
	}
	switch {
	case !c.HasSound:
	case c.SoundLost != "":
		say("\nThe video has sound, but it couldn't be decoded (%s): say so, and don't describe it.", c.SoundLost)
		ffmpeg("it")
	case len(c.WAV) == 0:
		say("\nThe video has a sound track, but no sound in this range.")
	default:
		say("\nThe sound from %s to %s is after the frames, as WAV audio.", videoTime(c.Got.From), videoTime(c.SoundTo))
		if c.SoundCut {
			say(" One call returns at most %.0f seconds of it: for more, call again with a later start.", videoread.MaxSound)
		}
		say(" It may not have reached you: some apps and models drop audio. If you can't hear it, say that the video has sound you couldn't hear, and don't describe speech, music or noise.")
	}
	return b.String()
}
