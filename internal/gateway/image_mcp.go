package gateway

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// magpie's image generation, the model Settings › Models › Images › Image generation
// names, is also an MCP server the gateway serves itself, beside image
// recognition's (JonahFu on X): Magpie Image (internal/imagemcp) is a stdio
// server the Library gives an agent on this computer, which a gateway in
// Docker, or an agent on another computer, has none of. Streamable HTTP at
// ImageMCPPath, served and guarded as VisionMCPPath is (serveMCP), with
// Magpie Image's tools and arguments (ImageToolProps, VideoToolProps)
// but where to save: the gateway can't write into the agent's project, so
// an image comes back in the answer, as MCP image content, and at a URL
// the gateway keeps it at for an hour (ImageMCPFiles); a video at the
// gateway's own /v1/videos/{id}/content. What draws is the images API
// itself (s.images, s.videosCreate), called in-process with the MCP
// request's caller, so a gateway key's models, limits and usage hold it
// as they hold /v1/images.

// ImageMCPPath is where the image generation MCP server is served.
const ImageMCPPath = "/mcp/magpie/image"

// ImageMCPFiles is where the images it made are served from.
const ImageMCPFiles = ImageMCPPath + "/files/"

// Under these keys of a tool result's _meta the image server tells a
// client that saves what it made (magpie tool) what its text tells an
// agent: the id to wait on with generation_result, and each file made, at
// its URL, and whether it is in the answer itself.
const (
	PendingMeta = "usemagpie.ai/pending"
	FilesMeta   = "usemagpie.ai/files"
)

// MadeFile is one file a tool result's FilesMeta names.
type MadeFile struct {
	URL    string `json:"url"`
	Inline bool   `json:"inline,omitempty"`
}

// withMeta is res with v under its _meta's key k.
func withMeta(res map[string]any, k string, v any) map[string]any {
	res["_meta"] = map[string]any{k: v}
	return res
}

// The tools Magpie Image and the image MCP server have.
const (
	GenerateImageTool    = "generate_image"
	GenerateVideoTool    = "generate_video"
	GenerationResultTool = "generation_result"
)

// ImageToolProps is generate_image's arguments but where to save: images
// says how an image to draw from may be given.
func ImageToolProps(images string) map[string]any {
	return map[string]any{
		"prompt":           map[string]any{"type": "string", "description": "What to draw, or how to change the reference images."},
		"size":             map[string]any{"type": "string", "description": "WIDTHxHEIGHT (1024x1024, 1536x1024, 1024x1536) or an aspect ratio (16:9). Default: the model's."},
		"n":                map[string]any{"type": "integer", "minimum": 1, "maximum": 4, "description": "How many images (default 1)."},
		"reference_images": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Images to edit or draw from: " + images + "."},
		"quality":          map[string]any{"type": "string", "description": "low, medium, high, xhigh, max or auto, for models that take it (xhigh and max: GPT Image 2.5 and later)."},
		"complexity":       map[string]any{"type": "string", "description": "low, medium or high: how much detail GPT Image 2.6 and later put in (default high)."},
		"background":       map[string]any{"type": "string", "description": "transparent, opaque or auto, for models that take it."},
		"resolution":       map[string]any{"type": "string", "enum": []string{"1K", "2K", "4K", "auto"}, "description": "How large to draw: 1K, 2K or 4K on the long side, with size's aspect ratio, for models that take it; auto for the model's own. Default: the user's setting."},
		vendorArg:          map[string]any{"type": "object", "description": "Fields of the model vendor's own, sent to it as they are, for what the other arguments don't cover, such as {\"negative_prompt\": \"text\", \"seed\": 42}, or {\"output_format\": \"gif\", \"frame_count\": 9} for a model that draws GIFs: only those the user asks for or the vendor's docs name."},
	}
}

// VideoToolProps is generate_video's arguments but where to save: image
// says how the image to animate may be given, images how those its
// subjects are drawn from may.
func VideoToolProps(image, images string) map[string]any {
	return map[string]any{
		"prompt":           map[string]any{"type": "string", "description": "What happens in the video: the subject, its motion, the camera."},
		"seconds":          map[string]any{"type": "integer", "minimum": 1, "maximum": 15, "description": "Length in whole seconds (1-15). Default: the model's (about 8)."},
		"size":             map[string]any{"type": "string", "description": "An aspect ratio (16:9, 9:16, 1:1, 4:3, 3:4, 3:2, 2:3) or WIDTHxHEIGHT (1280x720; its shorter side picks 480p, 720p or 1080p). Default: the model's. Leave it out unless a shape is asked for: some vendors refuse it."},
		"image":            map[string]any{"type": "string", "description": "An image to animate, the video's first frame: " + image + "."},
		"reference_images": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Images the video's subjects are drawn from: " + images + "."},
		vendorArg:          map[string]any{"type": "object", "description": "Fields of the model vendor's own, sent to it as they are, for what the other arguments don't cover, such as {\"aspect_ratio\": \"16:9\"}: only those the user asks for or the vendor's docs name. For a model that takes aspect_ratio and no size, put it here and leave size out."},
	}
}

// vendorArg is generate_image's and generate_video's argument for the
// fields of a vendor's own.
const vendorArg = "vendor_params"

// videoVendorFields are the vendors' own names for what a video is to be,
// which an agent also writes beside generate_video's arguments rather than
// in vendor_params (zhenghaojia1 on X: a relay's model takes aspect_ratio,
// and the tool dropped it without a word). Any other name beside them isn't
// sent: agents put words of their own in a call (Gemini CLI's
// wait_for_previous), which a vendor may refuse.
var videoVendorFields = []string{"aspect_ratio", "ratio", "resolution", "duration", "fps", "seed", "mode", "negative_prompt", "watermark", "generate_audio", "enable_audio"}

// imageVendorFields are those of an image. output_format is OpenAI's: a
// GIF is asked for with it, and frame_count and frame_duration_ms.
var imageVendorFields = []string{"aspect_ratio", "seed", "negative_prompt", "watermark", "prompt_extend", "output_format", "output_compression", "moderation", "style", "frame_count", "frame_duration_ms"}

// VideoVendorParams is the vendor's own fields that generate_video's
// arguments raw give, as the videos API takes them beside its own
// (filming.Extra).
func VideoVendorParams(raw json.RawMessage) (map[string]json.RawMessage, error) {
	return vendorParams(raw, videoVendorFields, `{"aspect_ratio": "16:9"}`, func(k string) error {
		if slices.Contains(filmingRead, k) {
			return fmt.Errorf("%s can't hold %s: %s takes prompt, seconds, size, image and reference_images as arguments of their own", vendorArg, k, GenerateVideoTool)
		}
		return nil
	})
}

// ImageVendorParams is VideoVendorParams for generate_image and the images
// API (drawing.Extra). output_format, which that API reads itself, is no
// argument of the tool's and is taken here.
func ImageVendorParams(raw json.RawMessage) (map[string]json.RawMessage, error) {
	return vendorParams(raw, imageVendorFields, `{"negative_prompt": "text", "seed": 42}`, func(k string) error {
		switch {
		case k == "stream" || k == "partial_images" || k == "response_format":
			return fmt.Errorf("%s can't hold %s: %s saves the finished images", vendorArg, k, GenerateImageTool)
		case k != "output_format" && slices.Contains(drawingRead, k):
			return fmt.Errorf("%s can't hold %s: %s takes prompt, size, n, reference_images, quality, complexity, background and resolution as arguments of their own", vendorArg, k, GenerateImageTool)
		}
		return nil
	})
}

// vendorParams is the vendor's own fields that a tool's arguments raw
// give: those of vendor_params, and those in beside that were written next
// to the other arguments. One that is null isn't sent. vendor_params may be
// the object or its JSON as text, as some models write an object; like is
// one, for the error. What the API reads itself is refused there (refused,
// asked with the name in lower case): the call would name it twice.
func vendorParams(raw json.RawMessage, beside []string, like string, refused func(k string) error) (map[string]json.RawMessage, error) {
	var all, own map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, err
	}
	given := all[vendorArg]
	var text string
	if json.Unmarshal(given, &text) == nil {
		given = json.RawMessage(text)
	}
	if len(bytes.TrimSpace(given)) > 0 {
		if err := json.Unmarshal(given, &own); err != nil {
			return nil, errors.New(vendorArg + ` is a JSON object of the vendor's own fields, such as ` + like)
		}
	}
	params := map[string]json.RawMessage{}
	put := func(k string, v json.RawMessage) {
		if v = bytes.TrimSpace(v); len(v) > 0 && string(v) != "null" {
			params[k] = v
		}
	}
	for _, k := range beside {
		put(k, all[k])
	}
	for k, v := range own {
		if string(bytes.TrimSpace(v)) != "null" {
			if err := refused(strings.ToLower(k)); err != nil {
				return nil, err
			}
		}
		put(k, v)
	}
	return params, nil
}

// ResultToolProps is generation_result's arguments.
func ResultToolProps() map[string]any {
	return map[string]any{
		"id": map[string]any{"type": "string", "description": "The id " + GenerateImageTool + " or " + GenerateVideoTool + " answered with."},
	}
}

// imageMCPWithin is how long a call waits for its image or video before it
// answers with an id to wait on (generation_result), as Magpie Image's
// answerWithin: agents give a tool call as little as 30 s (#575).
var imageMCPWithin = 20 * time.Second

// imageMCPPoll is how often a call asks after its video: as often as
// WorkBuddy's own CLI does, and no more.
var imageMCPPoll = videoBusyFirst

const (
	// imageMCPKeep is how long an image's file, and a job, is kept.
	imageMCPKeep = time.Hour
	// imageMCPGoing is how many images' drawings are under way at once, over
	// every caller: each goes on for imageMCPJobMost at most after the call
	// that began it has answered, holding its reference images, which are
	// imageMCPGoingRefs together over all of them (one alone may be more).
	imageMCPGoing     = 64
	imageMCPGoingRefs = 512 << 20
	// imageMCPRefs is how many reference images one call names, and
	// imageMCPRefBytes the most they are together, as data URLs.
	imageMCPRefs     = 16
	imageMCPRefBytes = 128 << 20
	// imageMCPFilesMost is how many bytes of images are kept at once; the
	// oldest go first.
	imageMCPFilesMost = 256 << 20
	// imageMCPInline is the largest image put in the answer itself.
	imageMCPInline = 5 << 20
	// imageMCPJobMost is how long a job may draw.
	imageMCPJobMost = 15 * time.Minute
)

const imageMCPFrom = "an http(s) URL or a data URL (data:image/png;base64,...); an absolute file path only for an agent on the computer magpie runs on"

// imageMCPTools are the server's tools as r's caller is given them: the
// models each generate tool may be asked for are those its key may use.
func imageMCPTools(r *http.Request) []any {
	ro := func(props map[string]any, video bool) map[string]any {
		_, shown, def := mediaModelsFor(r, video)
		props["model"] = mediaModelProp(video, shown, def)
		return map[string]any{"type": "object", "properties": props, "required": []string{"prompt"}}
	}
	return []any{
		map[string]any{
			"name":  GenerateImageTool,
			"title": "Generate image",
			"description": "Generate an image from a text prompt, or edit/combine images given as reference_images, with the image model set in Magpie (Settings → Models → Images → Image generation) or the one model names. " +
				"The image comes back in the answer and at a URL Magpie keeps it at for an hour (the link opens without a header, in a browser too, until it expires); nothing is saved in your project, so save it there yourself if you need it. " +
				"When it is not ready within about 20 seconds, the answer is an id to wait on with " + GenerationResultTool + " instead. Write a detailed prompt: subject, style, composition, colours, any text to render exactly.",
			"inputSchema": ro(ImageToolProps(imageMCPFrom+"s"), false),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": true},
		},
		map[string]any{
			"name":  GenerateVideoTool,
			"title": "Generate video",
			"description": "Generate a short video from a text prompt, optionally starting from an image to animate, with a video model set up in Magpie (the one model names, else the default). It takes from ten seconds to a few minutes; " +
				"the answer is the URL to download the mp4 from (with the same Authorization header this server is called with), or, when it is not ready within about 20 seconds, an id to wait on with " + GenerationResultTool + ". " +
				"Nothing is saved in your project. Describe the subject, the motion and the camera: what moves, how, and what the shot is.",
			"inputSchema": ro(VideoToolProps(imageMCPFrom, imageMCPFrom+"s"), true),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": true},
		},
		map[string]any{
			"name":  GenerationResultTool,
			"title": "Generation result",
			"description": "Wait for an image or video that " + GenerateImageTool + " or " + GenerateVideoTool + " said is still being made, by the id it gave, and get it. " +
				"It answers within about " + strconv.Itoa(int(imageMCPWithin/time.Second)) + " seconds: if it is still not ready, call this again with the same id (don't generate it again).",
			"inputSchema": map[string]any{"type": "object", "properties": ResultToolProps(), "required": []string{"id"}},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
	}
}

// imageMCPStore is what the image server keeps between calls: the jobs
// still drawing or drawn within the hour, and the images they made.
type imageMCPStore struct {
	mu      sync.Mutex
	jobs    map[string]*imageJob
	files   map[string]*imageFile
	order   []string // files, oldest first
	bytes   int
	going   int // drawings under way (imageMCPGoing)
	refs    int // and their reference images' length (imageMCPGoingRefs)
	running sync.WaitGroup
	// secret signs each file's URL (imageFileToken): made at the first
	// file, never written anywhere, so a restart, which loses the files,
	// loses the URLs with them
	secret []byte
}

// imageJob is one generate_image call's drawing: it goes on after the call
// that started it has answered.
type imageJob struct {
	id, key string
	started time.Time
	done    chan struct{}
	// result is the tool result, once done: its images are drawnImages,
	// read from their files at each answer (imageMCPAnswer)
	result map[string]any
	// use is what the call that started it used, which a
	// generation_result's row names too
	use *mcpUse
}

// drawnImage stands in a kept result for an image in its file: a result is
// kept for an hour, one a drawing, with no bound on how many, so it holds
// no image's bytes.
type drawnImage struct {
	name, mime string
	inline     bool // small enough to be in the answer, beside its URL
}

type imageFile struct {
	path      string // the bytes, on disk: a kept image is never held in memory
	size      int
	mime, key string
	made      time.Time
	mem       []byte // only when the file couldn't be written
}

// imageFilesDir is the folder kept images are written to, emptied the first
// time it is used in a run (the store is lost at a restart, and so are its URLs).
var imageFilesDir = sync.OnceValue(func() string {
	d := filepath.Join(settings.Dir(), "image-mcp")
	os.RemoveAll(d)
	return d
})

func (s *Server) imageMCP(w http.ResponseWriter, r *http.Request) {
	serveMCP(w, r, "magpie's image generation", imageServerName, visionMCPBody, s.imageMCPCall)
}

// imageMCPCall answers one request: its result, or its JSON-RPC error.
func (s *Server) imageMCPCall(r *http.Request, m mcpMessage) (any, map[string]any) {
	switch m.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": mcpVersion(m),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "magpie-image", "title": "Magpie Image", "version": Version},
			"instructions":    GenerateImageTool + " draws with the image model set in magpie (Settings → Models → Images → Image generation) and " + GenerateVideoTool + " makes a short video; images come back in the answer and at a URL, videos at a URL, nothing is saved in your project.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": imageMCPTools(r)}, nil
	case MediaModelMethod:
		var p struct {
			Tool  string `json:"tool"`
			Model string `json:"model"`
		}
		json.Unmarshal(m.Params, &p)
		if p.Tool != GenerateImageTool && p.Tool != GenerateVideoTool {
			return nil, map[string]any{"code": -32602, "message": "no tool " + p.Tool + " takes a model"}
		}
		ref, err := mediaModelFor(r, p.Tool, p.Model)
		if err != nil {
			return nil, map[string]any{"code": -32602, "message": err.Error()}
		}
		return map[string]any{"model": ref}, nil
	case MCPCalledMethod:
		return imageMCPCalled(r, m.Params)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params: " + err.Error()}
		}
		switch p.Name {
		case GenerateImageTool:
			return s.imageMCPDraw(r, p.Arguments), nil
		case GenerateVideoTool:
			return s.imageMCPFilm(r, p.Arguments), nil
		case GenerationResultTool:
			var a struct {
				ID string `json:"id"`
			}
			json.Unmarshal(p.Arguments, &a)
			return s.imageMCPResult(r, strings.TrimSpace(a.ID)), nil
		}
		return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": this server has " + GenerateImageTool + ", " + GenerateVideoTool + " and " + GenerationResultTool}
	}
	return nil, map[string]any{"code": -32601, "message": "method not found: " + m.Method}
}

// imageGenOff is the tools' answer while Settings turned image generation
// off, which turns video off with it.
func imageGenOff() (map[string]any, bool) {
	if settings.Ref().ImageGen != "off" {
		return nil, false
	}
	return toolResult("Image generation is off in magpie: pick a model for it in Settings → Models → Images → Image generation", true), true
}

// videoOffSays is what a caller is told while Settings turned video
// generation off.
const videoOffSays = "Video generation is off in magpie: pick a model for it in Settings → Models → Images → Video generation"

// videoGenOff is generate_video's answer while Settings turned video
// generation off, alone or with image generation (amuwall on X).
func videoGenOff() (map[string]any, bool) {
	if off, ok := imageGenOff(); ok {
		return off, true
	}
	if settings.Ref().VideoGen != "off" {
		return nil, false
	}
	return toolResult(videoOffSays, true), true
}

// imageMCPDraw starts generate_image's drawing and answers with what it
// made, or, while it is still drawing after imageMCPWithin, with its id.
func (s *Server) imageMCPDraw(r *http.Request, raw json.RawMessage) map[string]any {
	j, refused := s.imageDraw(r, raw, imageMCPBase(r))
	if refused != nil {
		return refused
	}
	return s.imageMCPAwait(r, j)
}

// imageDraw starts drawing what raw, generate_image's arguments, asks
// for, as r's caller: the job, whose result names each image at its URL
// under base, or the tool error it is refused with. The chat page draws
// through it too (chatTurn.draw).
func (s *Server) imageDraw(r *http.Request, raw json.RawMessage, base string) (*imageJob, map[string]any) {
	if off, ok := imageGenOff(); ok {
		return nil, off
	}
	var a struct {
		Prompt     string   `json:"prompt"`
		Model      string   `json:"model"`
		Size       string   `json:"size"`
		N          int      `json:"n"`
		References []string `json:"reference_images"`
		Quality    string   `json:"quality"`
		Complexity string   `json:"complexity"`
		Background string   `json:"background"`
		Resolution string   `json:"resolution"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, toolResult("invalid arguments: "+err.Error(), true)
	}
	if strings.TrimSpace(a.Prompt) == "" {
		return nil, toolResult(GenerateImageTool+" needs a prompt", true)
	}
	tier, err := ImageTier(a.Resolution, a.Size)
	if err != nil {
		return nil, toolResult(err.Error(), true)
	}
	own, err := ImageVendorParams(raw)
	if err != nil {
		return nil, toolResult(err.Error(), true)
	}
	req := map[string]any{"prompt": a.Prompt, "n": max(1, min(a.N, maxDrawings)), "response_format": "b64_json"}
	for k, v := range own {
		req[k] = v
	}
	// a model named goes to the images API named, so a gateway key's
	// models hold it there (#882)
	if strings.TrimSpace(a.Model) != "" {
		ref, err := mediaModelFor(r, GenerateImageTool, a.Model)
		if err != nil {
			return nil, toolResult(err.Error(), true)
		}
		req["model"] = ref
	}
	for k, v := range map[string]string{"size": a.Size, "quality": a.Quality, "complexity": a.Complexity, "background": a.Background, "resolution": tier} {
		if v != "" {
			req[k] = v
		}
	}
	hold, over, ok := s.imageStore.begin()
	if !ok {
		return nil, toolResult(fmt.Sprintf("%d images are being made already, as many as magpie draws at once: wait for one with %s, then ask again", imageMCPGoing, GenerationResultTool), true)
	}
	begun := false
	defer func() {
		if !begun {
			over()
		}
	}()
	edit := len(a.References) > 0
	size := len(a.Prompt)
	if edit {
		images, n, err := mcpImageSrcs(r, a.References, GenerateImageTool)
		if err != nil {
			return nil, toolResult(err.Error(), true)
		}
		if !hold(n) {
			return nil, toolResult(fmt.Sprintf("the images being made already have %d MB of reference images, as much as magpie holds at once: wait for one with %s, then ask again", imageMCPGoingRefs>>20, GenerationResultTool), true)
		}
		size += n
		req["images"] = images
	}
	who := access.Caller(r.Context())
	release, err := reserveFor(who, int64(size), "", limitClock())
	if err != nil {
		return nil, toolResult(err.Error(), true)
	}
	body, _ := json.Marshal(req)
	path := "/v1/images/generations"
	if edit {
		path = "/v1/images/edits"
	}
	// the drawing goes on when the call has answered: a job of its own,
	// with the call's caller (its key, its agent) but not its end
	in := inProcess(r, context.WithoutCancel(r.Context()), http.MethodPost, path, body)
	begun = true
	j := s.imageMCPStart(who.KeyID, mcpUseOf(r.Context()), func() map[string]any {
		defer over()
		defer release()
		ctx, cancel := context.WithTimeout(in.Context(), imageMCPJobMost)
		defer cancel()
		rec := &replyRecorder{header: http.Header{}}
		s.images(edit)(rec, in.WithContext(ctx))
		return s.imageMCPDrawn(rec, who.KeyID, base, AskedTier(tier, a.Size))
	})
	return j, nil
}

// imageMCPDrawn is the tool result of the images API's answer: each image
// in it and at its URL.
func (s *Server) imageMCPDrawn(rec *replyRecorder, key, base, tier string) map[string]any {
	var out struct {
		Model string `json:"model"`
		Data  []struct {
			B64     string `json:"b64_json"`
			URL     string `json:"url"`
			Mime    string `json:"mime_type"`
			Revised string `json:"revised_prompt"`
		} `json:"data"`
		Text string `json:"text"`
	}
	json.Unmarshal(rec.body.Bytes(), &out)
	if rec.code() != http.StatusOK {
		return toolResult("no image: "+imageMCPSaid(rec.body.Bytes()), true)
	}
	// the recorded reply is the images' base64 once more: the strings
	// parsed out of it are what is read from here
	rec.body = bytes.Buffer{}
	if len(out.Data) == 0 {
		return toolResult("no image came back", true)
	}
	var content []any
	var urls, lost, revised, pixels []string
	var files []MadeFile
	var fetched AnswerImages
	inlined, apart, more := 0, 0, 0
	// the vendor makes the list: what is said of it is bounded too
	lose := func(format string, a ...any) {
		if len(lost) < 4*maxAnswerImages {
			lost = append(lost, fmt.Sprintf(format, a...))
		}
	}
	for i, d := range out.Data {
		var img []byte
		mt := d.Mime
		var err error
		switch {
		case d.B64 != "" && len(files) >= maxAnswerImages:
			more++
			continue
		case d.B64 != "":
			if img, err = base64.StdEncoding.DecodeString(d.B64); err != nil {
				lose("image %d came back broken: %v", i+1, err)
				continue
			}
			out.Data[i].B64 = "" // each image's base64 goes as it is decoded
		case d.URL != "":
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			img, mt, err = fetched.Fetch(ctx, PublicClient(), d.URL)
			cancel()
			if err != nil {
				lose("image %d was drawn but couldn't be downloaded (%v); the vendor keeps it at %s for a while: download it from there", i+1, err, d.URL)
				continue
			}
		default:
			continue
		}
		// what the bytes are, over what the vendor says
		if sniffed := http.DetectContentType(img); strings.HasPrefix(sniffed, "image/") {
			mt = sniffed
		}
		if mt = typeSaid(mt, img); !strings.HasPrefix(mt, "image/") {
			mt = "image/png"
		}
		pixels = append(pixels, PixelsOf(img))
		at := s.imageMCPKeepFile(img, mt, key)
		urls = append(urls, base+ImageMCPFiles+at)
		inline := len(img) <= imageMCPInline && inlined+len(img) <= maxDrawings*imageMCPInline
		if inline {
			inlined += len(img)
		} else {
			apart++
		}
		name, _, _ := strings.Cut(at, "?")
		content = append(content, drawnImage{name: name, mime: mt, inline: inline})
		files = append(files, MadeFile{URL: urls[len(urls)-1], Inline: inline})
		if d.Revised != "" {
			revised = append(revised, d.Revised)
		}
	}
	if len(urls) == 0 {
		return toolResult(strings.Join(lost, "\n"), true)
	}
	var b strings.Builder
	what := "The image is"
	if len(urls) > 1 {
		what = "The images are"
	}
	fmt.Fprintf(&b, "Generated with %s. %s in this answer and can be downloaded for an hour from (the link opens without a header, in a browser too, until it expires; whoever has it can open the image):\n", out.Model, what)
	for _, u := range urls {
		fmt.Fprintf(&b, "- %s\n", u)
	}
	b.WriteString(PixelsSaid(pixels, tier))
	if apart > 0 {
		fmt.Fprintf(&b, "Images over %d MB are only at their URL.\n", imageMCPInline>>20)
	}
	for _, l := range lost {
		fmt.Fprintf(&b, "Not saved: %s\n", l)
	}
	if more > 0 {
		fmt.Fprintf(&b, "Not saved: %d more images, as only %d of one answer are kept.\n", more, maxAnswerImages)
	}
	if len(revised) > 0 {
		fmt.Fprintf(&b, "The model drew from this prompt: %s\n", clipText(revised[0], 16<<10))
	}
	if t := strings.TrimSpace(out.Text); t != "" {
		fmt.Fprintf(&b, "The model said: %s\n", clipText(t, 64<<10))
	}
	// kept for an hour: a list of images that couldn't be had is the
	// vendor's to make as long as it likes
	content = append([]any{map[string]any{"type": "text", "text": strings.Clone(clipText(b.String(), 256<<10))}}, content...)
	return withMeta(map[string]any{"content": content, "isError": false}, FilesMeta, files)
}

// imageMCPAnswer is result, as a finished drawing keeps it, as a call is
// answered with it: each image read from its file now. One no longer kept
// (imageMCPFilesMost of newer ones came after it) is said to be, and is
// neither in the answer nor in its list of files.
func (s *Server) imageMCPAnswer(result map[string]any) map[string]any {
	kept, _ := result["content"].([]any)
	if !slices.ContainsFunc(kept, func(c any) bool { _, ok := c.(drawnImage); return ok }) {
		return result
	}
	meta, _ := result["_meta"].(map[string]any)
	made, _ := meta[FilesMeta].([]MadeFile)
	st := &s.imageStore
	var text strings.Builder
	var images []any
	var files []MadeFile
	var gone []string
	i := 0
	for _, c := range kept {
		d, ok := c.(drawnImage)
		if !ok {
			if m, ok := c.(map[string]any); ok {
				said, _ := m["text"].(string)
				text.WriteString(said)
			}
			continue
		}
		var file MadeFile
		if i < len(made) {
			file = made[i]
		}
		i++
		img, ok := st.read(d.name, d.inline)
		if !ok {
			gone = append(gone, file.URL)
			continue
		}
		if d.inline {
			images = append(images, map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(img), "mimeType": d.mime})
		}
		files = append(files, file)
	}
	if len(files) == 0 {
		return toolResult("the images were made, but are no longer kept (magpie keeps the newest "+strconv.Itoa(imageMCPFilesMost>>20)+" MB of them, for an hour): generate them again", true)
	}
	for _, u := range gone {
		fmt.Fprintf(&text, "This image is no longer kept, as newer ones took its place: %s\n", u)
	}
	content := append([]any{map[string]any{"type": "text", "text": text.String()}}, images...)
	return withMeta(map[string]any{"content": content, "isError": false}, FilesMeta, files)
}

// read is whether the image name is still kept, and its bytes when they are
// wanted.
func (st *imageMCPStore) read(name string, wanted bool) ([]byte, bool) {
	st.mu.Lock()
	f := st.files[name]
	st.mu.Unlock()
	if f == nil {
		return nil, false
	}
	if !wanted || f.path == "" {
		return f.mem, true
	}
	b, err := os.ReadFile(f.path)
	return b, err == nil
}

// begin takes one of the imageMCPGoing drawings under way at once: hold
// counts n bytes of reference images it holds until it ends, false when they
// don't fit, and over gives it all back. ok is false when all are taken.
func (st *imageMCPStore) begin() (hold func(n int) bool, over func(), ok bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.going >= imageMCPGoing {
		return nil, nil, false
	}
	st.going++
	mine := 0
	return func(n int) bool {
			st.mu.Lock()
			defer st.mu.Unlock()
			if st.refs > 0 && st.refs+n > imageMCPGoingRefs {
				return false
			}
			st.refs += n
			mine += n
			return true
		}, func() {
			st.mu.Lock()
			defer st.mu.Unlock()
			st.going--
			st.refs -= mine
		}, true
}

// imageMCPFilm starts generate_video's video and answers with where to
// download it, or, while it is still being made after imageMCPWithin,
// with its id.
func (s *Server) imageMCPFilm(r *http.Request, raw json.RawMessage) map[string]any {
	if off, ok := videoGenOff(); ok {
		return off
	}
	var a struct {
		Prompt     string   `json:"prompt"`
		Model      string   `json:"model"`
		Seconds    any      `json:"seconds"`
		Size       string   `json:"size"`
		Image      string   `json:"image"`
		References []string `json:"reference_images"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return toolResult("invalid arguments: "+err.Error(), true)
	}
	if strings.TrimSpace(a.Prompt) == "" {
		return toolResult(GenerateVideoTool+" needs a prompt", true)
	}
	own, err := VideoVendorParams(raw)
	if err != nil {
		return toolResult(err.Error(), true)
	}
	req := map[string]any{"prompt": a.Prompt}
	size := len(a.Prompt)
	for k, v := range own {
		req[k] = v
		size += len(v)
	}
	if strings.TrimSpace(a.Model) != "" {
		ref, err := mediaModelFor(r, GenerateVideoTool, a.Model)
		if err != nil {
			return toolResult(err.Error(), true)
		}
		req["model"] = ref
	}
	switch v := a.Seconds.(type) {
	case nil:
	case float64:
		if v != float64(int(v)) || v < 1 || v > 15 {
			return toolResult("seconds is a whole number from 1 to 15", true)
		}
		req["seconds"] = strconv.Itoa(int(v))
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 || n > 15 {
			return toolResult("seconds is a whole number from 1 to 15", true)
		}
		req["seconds"] = strconv.Itoa(n)
	default:
		return toolResult("seconds is a whole number from 1 to 15", true)
	}
	if a.Size != "" {
		req["size"] = a.Size
	}
	if a.Image != "" {
		src, err := mcpImageSrc(r, strings.TrimSpace(a.Image), GenerateVideoTool)
		if err != nil {
			return toolResult(err.Error(), true)
		}
		size += len(src)
		req["input_reference"] = map[string]string{"image_url": src}
	}
	if len(a.References) > 0 {
		refs, n, err := mcpImageSrcs(r, a.References, GenerateVideoTool)
		if err != nil {
			return toolResult(err.Error(), true)
		}
		size += n
		req["reference_images"] = refs
	}
	release, err := reserveFor(access.Caller(r.Context()), int64(size), "", limitClock())
	if err != nil {
		return toolResult(err.Error(), true)
	}
	body, _ := json.Marshal(req)
	rec := &replyRecorder{header: http.Header{}}
	s.videosCreate(rec, inProcess(r, r.Context(), http.MethodPost, "/v1/videos", body))
	release()
	if rec.code() != http.StatusOK {
		return toolResult("no video: "+imageMCPSaid(rec.body.Bytes()), true)
	}
	var v struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(rec.body.Bytes(), &v) != nil || v.ID == "" {
		return toolResult("no video: the answer has no id: "+imageMCPSaid(rec.body.Bytes()), true)
	}
	return s.imageMCPVideo(r, v.ID)
}

// imageMCPVideo asks after video id until it is made, fails, or
// imageMCPWithin has passed.
func (s *Server) imageMCPVideo(r *http.Request, id string) map[string]any {
	deadline := time.Now().Add(imageMCPWithin)
	started := time.Now()
	for {
		in := inProcess(r, r.Context(), http.MethodGet, "/v1/videos/"+id, nil)
		in.SetPathValue("id", id)
		rec := &replyRecorder{header: http.Header{}}
		s.videosGet(rec, in)
		next := imageMCPPoll
		if rec.code() == http.StatusTooManyRequests {
			// the vendor asked to wait (WorkBuddy's 429): the video goes on
			next = max(next, retryAfter(rec.header, time.Now()))
			if !time.Now().Add(next).Before(deadline) {
				return withMeta(toolResult(fmt.Sprintf("The video is still being made (%d s so far), but its vendor asked to wait before it is asked after again (%s). It goes on without this call. "+
					"Don't ask for it again: in %d s, call %s with id %q to wait for it and get where to download it.\n", int(time.Since(started)/time.Second), imageMCPSaid(rec.body.Bytes()), waitSeconds(next), GenerationResultTool, id), false), PendingMeta, id)
			}
			select {
			case <-r.Context().Done():
				return toolResult("the call ended before the video was made: call "+GenerationResultTool+" with id "+strconv.Quote(id), true)
			case <-time.After(next):
			}
			continue
		}
		if rec.code() != http.StatusOK {
			return toolResult(fmt.Sprintf("asking after the video (%s): %s", id, imageMCPSaid(rec.body.Bytes())), true)
		}
		var v struct {
			Status  string `json:"status"`
			Model   string `json:"model"`
			Seconds string `json:"seconds"`
			Error   *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(rec.body.Bytes(), &v)
		// the video's model, provider/model, for a call that only asks after it
		mcpUseOf(r.Context()).usedRef(v.Model)
		switch v.Status {
		case "completed":
			length := ""
			if v.Seconds != "" {
				length = v.Seconds + "-second "
			}
			at := imageMCPBase(r) + "/v1/videos/" + id + "/content"
			return withMeta(toolResult(fmt.Sprintf("Generated a %svideo with %s. Download the mp4 from (with the same Authorization header as this server, from another computer):\n- %s\n", length, v.Model, at), false), FilesMeta, []MadeFile{{URL: at}})
		case "failed":
			msg := "it gave no reason"
			if v.Error != nil && v.Error.Message != "" {
				msg = v.Error.Message
			}
			return toolResult("the video failed: "+msg, true)
		}
		if !time.Now().Add(imageMCPPoll).Before(deadline) {
			return withMeta(toolResult(fmt.Sprintf("The video is still being made (%s, %d s so far; it can take a few minutes). It goes on without this call. "+
				"Don't ask for it again: call %s with id %q to wait for it and get where to download it.\n", cmp.Or(v.Status, "queued"), int(time.Since(started)/time.Second), GenerationResultTool, id), false), PendingMeta, id)
		}
		select {
		case <-r.Context().Done():
			return toolResult("the call ended before the video was made: call "+GenerationResultTool+" with id "+strconv.Quote(id), true)
		case <-time.After(imageMCPPoll):
		}
	}
}

// imageMCPResult is generation_result's answer for id: a video's, by its
// own id, or a drawing's, started by the same key.
func (s *Server) imageMCPResult(r *http.Request, id string) map[string]any {
	if id == "" {
		return toolResult(GenerationResultTool+" needs the id "+GenerateImageTool+" or "+GenerateVideoTool+" answered with", true)
	}
	if strings.HasPrefix(id, "video_") {
		return s.imageMCPVideo(r, id)
	}
	st := &s.imageStore
	st.mu.Lock()
	j := st.jobs[id]
	st.mu.Unlock()
	if j == nil || j.key != access.Caller(r.Context()).KeyID {
		return toolResult(fmt.Sprintf("no image is being made as %q (magpie may have been restarted, or it was made over an hour ago): generate it again", id), true)
	}
	return s.imageMCPAwait(r, j)
}

// imageMCPStart runs draw as a job started by key, in a call that is use.
func (s *Server) imageMCPStart(key string, use *mcpUse, draw func() map[string]any) *imageJob {
	st := &s.imageStore
	j := &imageJob{id: "img_" + randomHex(12), key: key, started: time.Now(), done: make(chan struct{}), use: use}
	st.mu.Lock()
	if st.jobs == nil {
		st.jobs = map[string]*imageJob{}
	}
	for id, old := range st.jobs {
		select {
		case <-old.done:
			if time.Since(old.started) > imageMCPKeep {
				delete(st.jobs, id)
			}
		default:
		}
	}
	st.jobs[j.id] = j
	st.running.Add(1)
	st.mu.Unlock()
	go func() {
		defer st.running.Done()
		defer close(j.done)
		defer func() {
			if panicked("an image's drawing", recover()) {
				j.result = toolResult(errBroke.Error(), true)
			}
		}()
		// gone within its hour, though no drawing follows to sweep it
		defer time.AfterFunc(imageMCPKeep+time.Minute, func() {
			defer contained("an image's job at its hour")
			st.mu.Lock()
			defer st.mu.Unlock()
			delete(st.jobs, j.id)
		})
		j.result = draw()
		// a drawing holds the reply, its copies and the images for a moment:
		// give the heap back to the system at once, as it is not asked again
		debug.FreeOSMemory()
	}()
	return j
}

// imageMCPAwait waits up to imageMCPWithin for j.
func (s *Server) imageMCPAwait(r *http.Request, j *imageJob) map[string]any {
	limit := time.NewTimer(imageMCPWithin)
	defer limit.Stop()
	select {
	case <-j.done:
		mcpUseOf(r.Context()).from(j.use)
		return s.imageMCPAnswer(j.result)
	case <-limit.C:
	case <-r.Context().Done():
	}
	return withMeta(toolResult(fmt.Sprintf("The image is still being made (%d s so far; it can take a few minutes). It goes on without this call. "+
		"Don't ask for it again: call %s with id %q to wait for it and get it.\n", int(time.Since(j.started)/time.Second), GenerationResultTool, j.id), false), PendingMeta, j.id)
}

// onlyPixels says a browser that opens a file of this type on its own shows
// a picture or plays a video and runs nothing in it. The type is a vendor's
// word where the bytes don't say, so what isn't listed is taken for a page.
func onlyPixels(mt string) bool {
	switch mt {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif",
		"image/bmp", "image/heic", "image/heif", "image/tiff", "image/x-icon",
		"video/mp4":
		return true
	}
	return false
}

// imageMCPKeepFile keeps img for an hour, for key, and is its file's name
// with the token that opens it (?t=, imageFileToken).
func (s *Server) imageMCPKeepFile(img []byte, mt, key string) string {
	st := &s.imageStore
	name := randomHex(16) + extOf(mt)
	made := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.files == nil {
		st.files = map[string]*imageFile{}
	}
	if st.secret == nil {
		st.secret = make([]byte, 32)
		rand.Read(st.secret)
	}
	// on disk: images held for an hour in memory were up to 256 MB of the
	// process's, for as long as no new image pushed them out
	dir := imageFilesDir()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o700); err != nil || os.WriteFile(path, img, 0o600) != nil {
		path = ""
	}
	f := &imageFile{path: path, size: len(img), mime: mt, key: key, made: made}
	if path == "" {
		f.mem = img
	}
	st.files[name] = f
	at := name + "?" + imageTokenParam + "=" + imageFileToken(st.secret, name, key, made.Add(imageMCPKeep).Unix())
	st.order = append(st.order, name)
	st.bytes += len(img)
	for len(st.order) > 1 && (st.bytes > imageMCPFilesMost || time.Since(st.files[st.order[0]].made) > imageMCPKeep) {
		old := st.order[0]
		st.order = st.order[1:]
		st.drop(old)
	}
	// and gone at its hour even when no image follows it
	time.AfterFunc(imageMCPKeep+time.Minute, func() {
		st.mu.Lock()
		defer st.mu.Unlock()
		if f := st.files[name]; f != nil {
			st.order = slices.DeleteFunc(st.order, func(n string) bool { return n == name })
			st.drop(name)
		}
	})
	return at
}

// drop forgets the file name and removes its bytes; under st.mu.
func (st *imageMCPStore) drop(name string) {
	f := st.files[name]
	if f == nil {
		return
	}
	st.bytes -= f.size
	delete(st.files, name)
	if f.path != "" {
		os.Remove(f.path)
	}
}

// imageTokenParam is the query parameter of a file's URL that holds its
// token (imageFileToken).
const imageTokenParam = "t"

// imageFileToken is what opens the file name, made for key, until exp
// (Unix seconds), without a header (dhanyqaz on Discord: a model hands a
// person the URL, and a browser sends no key): "<exp>.<HMAC-SHA256 of
// name, exp and key under the store's secret>". It names neither the key
// nor its id, only proves the gateway handed the URL out; a token for one
// file, key or expiry is no other's.
func imageFileToken(secret []byte, name, key string, exp int64) string {
	m := hmac.New(sha256.New, secret)
	fmt.Fprintf(m, "magpie image file\x00%s\x00%d\x00%s", name, exp, key)
	return strconv.FormatInt(exp, 10) + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// imageTokenAsked: r is a GET or HEAD of one of the image server's files
// with a token and no key, which lanGuard lets through to imageMCPFile
// for it to judge the token; anything else is judged as every request is.
func imageTokenAsked(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead || r.URL.RawPath != "" {
		return false
	}
	name, ok := strings.CutPrefix(r.URL.Path, ImageMCPFiles)
	return ok && name != "" && !strings.Contains(name, "/") && r.URL.Query().Get(imageTokenParam) != "" && len(callerKeys(r)) == 0
}

// tokenOpens: r's token is the one the gateway made for f, named name,
// and it hasn't expired; under st.mu.
func (st *imageMCPStore) tokenOpens(r *http.Request, name string, f *imageFile) bool {
	t := r.URL.Query().Get(imageTokenParam)
	exp, _, ok := strings.Cut(t, ".")
	if !ok || st.secret == nil {
		return false
	}
	n, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || time.Now().Unix() > n {
		return false
	}
	return hmac.Equal([]byte(t), []byte(imageFileToken(st.secret, name, f.key, n)))
}

// imageMCPFile serves an image the server made: to the key that had it
// made, guarded as the server is, or to whoever has the URL it was handed
// out at, with its token, within the hour. The token is the only thing
// that lets a request without that key in: the allow list, sharing and a
// web page's Origin are judged as for every request.
func (s *Server) imageMCPFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "GET an image here", http.StatusMethodNotAllowed)
		return
	}
	name := r.PathValue("name")
	st := &s.imageStore
	st.mu.Lock()
	f := st.files[name]
	if f != nil && time.Since(f.made) > imageMCPKeep {
		f = nil
	}
	tokened := f != nil && st.tokenOpens(r, name, f)
	st.mu.Unlock()
	// the key that had it made is still on: revoking a key takes its
	// links with it (read outside the store's lock: it reads a file)
	tokened = tokened && (f.key == "" || access.On(f.key))
	if !local(r) && !sharedWith(r) && !(tokened && keyedFrom(r)) {
		if keyedFrom(r) && len(callerKeys(r)) == 0 {
			// lanGuard let a token through that opens nothing: refused
			// as a request without a key is
			writeError(w, provider.Chat, http.StatusUnauthorized, refusedKey(""))
			return
		}
		http.Error(w, "magpie's images are served to another machine only when magpie is shared on the local network and the request carries a gateway key (Authorization: Bearer <key>) or the link's own token", http.StatusForbidden)
		return
	}
	if o := r.Header.Get("Origin"); o != "" && !corsAllowed(o) {
		http.Error(w, "magpie's images are served to agents, not web pages", http.StatusForbidden)
		return
	}
	// another key's image is as good as none: its name says nothing
	if f == nil || !tokened && f.key != access.Caller(r.Context()).KeyID {
		http.Error(w, "no such image: images are kept for an hour, and only for the key that had them made or the link they were handed out at", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", f.mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if !onlyPixels(f.mime) {
		// a vendor's SVG, or anything not known to be pixels alone, runs
		// nothing opened on its own: script in it would be on the
		// gateway's own origin, which a local page may ask without a key
		// (as the GUI's SVG icons are served)
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	// ranges, which a player asks a video in (Safari only plays an MP4
	// served so)
	if f.path == "" {
		http.ServeContent(w, r, "", f.made, bytes.NewReader(f.mem))
		return
	}
	file, err := os.Open(f.path)
	if err != nil {
		http.Error(w, "no such image", http.StatusNotFound)
		return
	}
	defer file.Close()
	http.ServeContent(w, r, "", f.made, file)
}

// imageMCPBase is the address the agent reaches the gateway at, for the
// URLs it is given.
func imageMCPBase(r *http.Request) string {
	if u := publicURL(); u != "" {
		return u
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// inProcess is r, an MCP request, as a request of the gateway's own API at
// path with body, carrying r's caller (its key, its agent) under ctx.
func inProcess(r *http.Request, ctx context.Context, method, path string, body []byte) *http.Request {
	in := r.Clone(ctx)
	in.Method = method
	u := *r.URL
	u.Path, u.RawPath, u.RawQuery = path, "", ""
	in.URL = &u
	in.RequestURI = path
	in.Body, in.ContentLength = http.NoBody, 0
	if body != nil {
		in.Body, in.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		in.Header.Set("Content-Type", "application/json")
	} else {
		in.Header.Del("Content-Type")
	}
	in.Header.Del("Content-Encoding")
	in.Header.Del("Content-Length")
	// a reply that comes back compressed couldn't be read here
	in.Header.Del("Accept-Encoding")
	in.Header.Del("Mcp-Session-Id")
	return in
}

// replyRecorder takes what one of the gateway's handlers answers.
type replyRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *replyRecorder) Header() http.Header { return w.header }

func (w *replyRecorder) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}

func (w *replyRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.body.Len()+len(b) > 512<<20 {
		return 0, errors.New("the reply is too large")
	}
	return w.body.Write(b)
}

func (w *replyRecorder) code() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

// imageMCPSaid is the message of an error the gateway answered with, else the
// answer itself.
func imageMCPSaid(data []byte) string {
	var e struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error != nil && e.Error.Message != "" {
		return e.Error.Message
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 500 {
		s = s[:500] + "…"
	}
	return s
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}
