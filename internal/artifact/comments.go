package artifact

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// Comments (docs/subsystems/artifacts.md, "Comments"): threads people
// leave on an artifact's page, each at a spot on it, as claude.ai's
// artifact shell keeps them. The viewer shell (shell.js) shows and
// writes them; a page that declares comments writes them too, through
// its runtime. A thread can be sent to an agent, which changes the page
// and answers in the thread. They are kept in comments.json, beside the
// artifact's meta.json, and go with it.

const (
	commentsName = "comments.json"
	// MaxCommentText is the most a comment's text holds, in bytes
	MaxCommentText = 4096
	// MaxThreads is the most threads an artifact keeps, MaxReplies the
	// most comments a thread does
	MaxThreads     = 500
	MaxReplies     = 200
	maxThreadLabel = 128
	maxDetail      = 512
	maxQuote       = 512
	maxAnchor      = 1024
	// MaxCommentImages is the most images one comment holds; MaxCommentImage
	// is the largest image in bytes; maxCommentImagesTotal caps disk per artifact.
	MaxCommentImages      = 4
	MaxCommentImage       = 5 << 20
	maxCommentImagesTotal = 200
	commentImagesDir      = "comment-images"
)

// Anchor is where a thread sits on the page: an element, by the path the
// shell's click or the page's anchorFor makes, and a point in it (x, y,
// each 0 to 1 of the element's box). W and H, when non-zero, describe a
// dragged area box relative to the element's box. Name is a page's own
// name for the spot (customAnchors), when it places its pins itself.
type Anchor struct {
	Path string  `json:"path,omitempty"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w,omitempty"`
	H    float64 `json:"h,omitempty"`
	Name string  `json:"name,omitempty"`
}

// Comment is one comment in a thread.
type Comment struct {
	ID     string `json:"id"`
	Author string `json:"author"`
	// Agent, for a comment an agent wrote: who (claude, codex, …)
	Agent string `json:"agent,omitempty"`
	// Visitor, for one written on the artifact's link: the name its writer
	// typed there, which proves nothing (visitors.go)
	Visitor string     `json:"visitor,omitempty"`
	Text    string     `json:"text"`
	At      time.Time  `json:"at"`
	Edited  *time.Time `json:"edited,omitempty"`
	// Images are comment-image IDs stored under <artifact>/comment-images/
	Images []string `json:"images,omitempty"`
	// Sent: the comment was sent to an agent
	Sent bool `json:"sent,omitempty"`
}

// Run is an agent at work on a thread's request.
type Run struct {
	Agent string `json:"agent"`
	// State is waiting, working, done or failed
	State string    `json:"state"`
	Error string    `json:"error,omitempty"`
	At    time.Time `json:"at"`
	// Version is the version the run published, when it did
	Version int `json:"version,omitempty"`
	// By is the magpie that has it, while it hasn't ended (atwork.go)
	By string `json:"by,omitempty"`
}

// unended is whether r still waits for its agent, or for its answer.
func (r *Run) unended() bool {
	return r != nil && (r.State == "waiting" || r.State == "working")
}

// shown is r as a reader gets it: which process has it is the store's own.
func (r *Run) shown() *Run {
	if r == nil || r.By == "" {
		return r
	}
	s := *r
	s.By = ""
	return &s
}

// Thread is a comment and its replies, at one spot on the page.
type Thread struct {
	ID string `json:"id"`
	// Anchor is nil for a comment on the artifact as a whole
	Anchor *Anchor `json:"anchor,omitempty"`
	// Label names the spot in a few words; Detail says more, for the
	// agent; Quote is the text the person selected there
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
	Quote  string `json:"quote,omitempty"`
	// Version is the version the thread was started on
	Version  int       `json:"version"`
	Author   string    `json:"author"`
	Created  time.Time `json:"created"`
	Resolved bool      `json:"resolved,omitempty"`
	Comments []Comment `json:"comments"`
	Run      *Run      `json:"run,omitempty"`
	// Link is the shared link the thread was started on, by its id; ""
	// for one of the viewer's own
	Link string `json:"link,omitempty"`
}

// ListedThread is a thread as the viewer's list has it, for the version
// the viewer shows.
type ListedThread struct {
	Thread
	// Here is whether the thread is on the version shown; Home is the
	// version it opens on from another: the one it was started on, or the
	// newest when that one is unknown or gone
	Here bool `json:"here"`
	Home int  `json:"home"`
	// OnLink is whether the link a visitor's thread is on is still up
	OnLink bool `json:"onLink,omitempty"`
	// Draft is what an agent made of a visitor's thread, until it is used
	Draft *Draft `json:"draft,omitempty"`
}

// ListThreads is ts as the viewer lists them on version n of a. A
// comment is about the version it was made on, so a thread is on that
// one, and on each one its conversation went on to: the version that was
// the newest when an agent answered, the one its run published, and,
// while a run waits or works, the newest now (the agent publishes before
// it answers, and the viewer moves there at once). Of those, only the
// ones that came out after the thread was started: a comment made on an
// old version isn't brought to a newer one that was there already. A
// version the page saved itself is the viewer's own work on the page,
// not a new one to review: it keeps the threads of the version before.
func ListThreads(a *Artifact, ts []Thread, n int) []ListedThread {
	vs := a.Versions
	// from: the version n goes on from, by the page's own saves alone
	from := n
	for i := len(vs) - 1; i > 0; i-- {
		if vs[i].N == from && vs[i].Agent == PageAgent {
			from = vs[i-1].N
		}
	}
	out := make([]ListedThread, 0, len(ts))
	for _, t := range ts {
		l := ListedThread{Thread: t, Home: t.Version}
		if t.Version <= 0 || a.Version(t.Version) == nil {
			l.Home = a.Latest().N
		}
		on := func(v int) { l.Here = l.Here || from <= v && v <= n }
		on(l.Home)
		// a publish is stamped in whole milliseconds (nextStamp)
		start := t.Created.Truncate(time.Millisecond)
		newestAt := func(when time.Time) {
			i, _ := slices.BinarySearchFunc(vs, when, func(v Version, when time.Time) int {
				if v.At.After(when) {
					return 1
				}
				return -1
			})
			if i > 0 && !vs[i-1].At.Before(start) {
				on(vs[i-1].N)
			}
		}
		for _, c := range t.Comments {
			if c.Agent != "" {
				newestAt(c.At)
			}
		}
		if r := t.Run; r != nil {
			if r.Version > 0 {
				on(r.Version)
			}
			if r.State == "waiting" || r.State == "working" {
				newestAt(time.Now())
			}
		}
		out = append(out, l)
	}
	return out
}

// CommentError is a comment call refused, with the contract's code.
type CommentError struct {
	Code, Message string
}

func (e *CommentError) Error() string { return e.Code + ": " + e.Message }

func commentInvalid(f string, a ...any) error {
	return &CommentError{Code: "invalid", Message: fmt.Sprintf(f, a...)}
}

// CheckCommentText is the contract's rule for a comment's text: plain
// text, not empty, at most 4 KiB, no control characters but newlines
// and tabs. A page may write the text for the viewer, who only reads it
// before Send: what they can't see there (Shown) isn't kept.
func CheckCommentText(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", commentInvalid("a comment has text")
	}
	if len(s) > MaxCommentText {
		return "", commentInvalid("a comment is at most %d bytes as UTF-8; this one is %d", MaxCommentText, len(s))
	}
	if !utf8.ValidString(s) {
		return "", commentInvalid("a comment is UTF-8 text")
	}
	for _, r := range s {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return "", commentInvalid("a comment has no control characters but newlines and tabs")
		}
	}
	if s = Shown(s); strings.TrimSpace(s) == "" {
		return "", commentInvalid("a comment has text that can be seen")
	}
	return s, nil
}

// plainLine is s cut to most bytes, on a rune, with control characters
// made spaces and nothing in it that can't be seen (Shown).
func plainLine(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.TrimSpace(Shown(s))
	for len(s) > most {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}

// CheckAnchor is a's own copy, checked: a path or a name, and a point in
// the element's box.
func CheckAnchor(a *Anchor) (*Anchor, error) {
	if a == nil {
		return nil, nil
	}
	c := *a
	if c.Path == "" && c.Name == "" {
		return nil, commentInvalid("an anchor has the path anchorFor gave")
	}
	if len(c.Path) > maxAnchor || len(c.Name) > 256 {
		return nil, commentInvalid("an anchor's path is at most %d bytes, its name 256", maxAnchor)
	}
	for _, s := range []string{c.Path, c.Name} {
		if strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '\u200b' || r == '\ufeff' }) >= 0 || !utf8.ValidString(s) {
			return nil, commentInvalid("an anchor has no control or invisible characters")
		}
	}
	for _, v := range []float64{c.X, c.Y, c.W, c.H} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, commentInvalid("an anchor's coordinates are numbers")
		}
	}
	c.X, c.Y = min(max(c.X, 0), 1), min(max(c.Y, 0), 1)
	if c.W < 0 {
		c.W = 0
	} else if c.W > 1 {
		c.W = 1
	}
	if c.H < 0 {
		c.H = 0
	} else if c.H > 1 {
		c.H = 1
	}
	return &c, nil
}

// NewThread is what starts a thread.
type NewThread struct {
	Anchor               *Anchor
	Label, Detail, Quote string
	Version              int
	Author, Agent, Text  string
	Images               []string
	Sent                 bool
}

// ShellToken is the token artifact id's viewer shell holds: it reads and
// writes the artifact's comments, and nothing else. The page holds its
// own (PageToken), which the shell's never is.
func ShellToken(id string) (string, error) {
	k, err := pageSecret()
	if err != nil {
		return "", err
	}
	at, err := addressOf(id)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte("artifact-shell\x00" + at))
	return hex.EncodeToString(m.Sum(nil)), nil
}

// ShellTokenOK is whether t is artifact id's shell token.
func ShellTokenOK(id, t string) bool {
	want, err := ShellToken(id)
	return err == nil && t != "" && hmac.Equal([]byte(want), []byte(t))
}

func commentsPath(id string) string { return filepath.Join(folder(id), commentsName) }

// readThreads is the artifact's threads, a run whose magpie is gone ended;
// none when it has no file yet.
func readThreads(id string) ([]Thread, error) {
	ts, gone, err := sure(func() ([]Thread, error) { return savedThreads(id) }, func(ts []Thread) (gone map[string]string) {
		for _, t := range ts {
			gone = t.Run.left(gone, id, t.ID)
		}
		return gone
	})
	for i, t := range ts {
		if _, ok := gone[t.ID]; ok {
			ts[i].Run = t.Run.quit()
		}
	}
	return ts, err
}

// savedThreads is the threads as their file has them.
func savedThreads(id string) ([]Thread, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(commentsPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(folder(id), metaName)); err != nil {
			return nil, ErrNotFound
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Threads []Thread `json:"threads"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		// unknown, not empty: a write over it would lose every thread
		return nil, fmt.Errorf("%s: %w", commentsPath(id), err)
	}
	return f.Threads, nil
}

func writeThreads(id string, ts []Thread) error {
	if ts == nil {
		ts = []Thread{}
	}
	b, err := json.MarshalIndent(map[string]any{"threads": ts}, "", "  ")
	if err != nil {
		return err
	}
	if err := edit.WriteAtomic(commentsPath(id), b); err != nil {
		return err
	}
	os.Chmod(commentsPath(id), 0o600)
	tell(Change{Artifact: id, Comments: true})
	return nil
}

// Threads is the artifact's threads, the oldest first.
func Threads(id string) ([]Thread, error) {
	ts, err := readThreads(id)
	for i := range ts {
		ts[i].Run = ts[i].Run.shown()
	}
	return ts, err
}

// CommentsStamp moves whenever the artifact's comments are written, by
// this process or another: their file's time and size.
func CommentsStamp(id string) string {
	fi, err := os.Stat(commentsPath(id))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", fi.ModTime().UnixNano(), fi.Size())
}

// changeThreads reads the threads, lets fn change them and writes them,
// under the store's lock.
func changeThreads(id string, fn func([]Thread) ([]Thread, error)) error {
	defer lock()()
	if _, err := readMeta(id); err != nil {
		return err
	}
	ts, err := readThreads(id)
	if err != nil {
		return err
	}
	if ts, err = fn(ts); err != nil {
		return err
	}
	return writeThreads(id, ts)
}

func threadAt(ts []Thread, tid string) int {
	return slices.IndexFunc(ts, func(t Thread) bool { return t.ID == tid })
}

func notFound(what string) error {
	return &CommentError{Code: "not_found", Message: "no such " + what}
}

var commentImageIDRe = lazyre.New(`^ci_[a-z2-7]{16}\.(jpg|png|webp|gif)$`)

var commentImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

var commentImageMIME = map[string]string{
	".jpg":  "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".gif":  "image/gif",
}

// ValidCommentImageID reports whether name is a valid comment image identifier.
func ValidCommentImageID(name string) bool { return commentImageIDRe.MatchString(name) }

func commentImageMagicOK(data []byte, ct string) bool {
	switch ct {
	case "image/jpeg":
		return len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
	case "image/png":
		return len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n"
	case "image/gif":
		return len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a")
	case "image/webp":
		return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	}
	return false
}

// SaveCommentImage stores one image attachment for artifact id's comments and
// returns its ID.
func SaveCommentImage(id string, data []byte, contentType string) (string, error) {
	ct, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(contentType)), ";")
	ext := commentImageTypes[ct]
	if ext == "" {
		return "", commentInvalid("a comment image is JPEG, PNG, WebP or GIF")
	}
	if len(data) == 0 || len(data) > MaxCommentImage {
		return "", commentInvalid("a comment image is 1 byte to %d MiB", MaxCommentImage>>20)
	}
	if !commentImageMagicOK(data, ct) {
		return "", commentInvalid("the file's bytes don't match %s", ct)
	}
	defer lock()()
	if _, err := readMeta(id); err != nil {
		return "", err
	}
	dir := filepath.Join(folder(id), commentImagesDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if ents, err := os.ReadDir(dir); err == nil && len(ents) >= maxCommentImagesTotal {
		return "", &CommentError{Code: "upstream_error", Message: fmt.Sprintf("an artifact keeps at most %d comment images", maxCommentImagesTotal)}
	}
	imgID := "ci_" + randomID() + ext
	if err := os.WriteFile(filepath.Join(dir, imgID), data, 0o600); err != nil {
		return "", err
	}
	return imgID, nil
}

// CommentImageFile returns the on-disk path and MIME type of comment image imgID
// on artifact id.
func CommentImageFile(id, imgID string) (string, string, error) {
	if !ValidID(id) || !ValidCommentImageID(imgID) {
		return "", "", notFound("image")
	}
	p := filepath.Join(folder(id), commentImagesDir, imgID)
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return "", "", notFound("image")
	}
	return p, commentImageMIME[filepath.Ext(imgID)], nil
}

func checkCommentImages(id string, imgs []string) ([]string, error) {
	if len(imgs) == 0 {
		return nil, nil
	}
	if len(imgs) > MaxCommentImages {
		return nil, commentInvalid("a comment attaches at most %d images", MaxCommentImages)
	}
	out := make([]string, 0, len(imgs))
	for _, img := range imgs {
		if !ValidCommentImageID(img) {
			return nil, commentInvalid("invalid comment image id")
		}
		if _, _, err := CommentImageFile(id, img); err != nil {
			return nil, notFound("image")
		}
		if !slices.Contains(out, img) {
			out = append(out, img)
		}
	}
	return out, nil
}

// StartThread starts a thread on artifact id with its first comment.
func StartThread(id string, n NewThread) (Thread, error) {
	text, err := CheckCommentText(n.Text)
	if err != nil {
		return Thread{}, err
	}
	anchor, err := CheckAnchor(n.Anchor)
	if err != nil {
		return Thread{}, err
	}
	imgs, err := checkCommentImages(id, n.Images)
	if err != nil {
		return Thread{}, err
	}
	now := time.Now().UTC()
	t := Thread{
		ID: "t_" + randomID(), Anchor: anchor, Version: n.Version, Author: n.Author, Created: now,
		Label: plainLine(n.Label, maxThreadLabel), Detail: plainLine(n.Detail, maxDetail), Quote: plainLine(n.Quote, maxQuote),
		Comments: []Comment{{ID: "c_" + randomID(), Author: n.Author, Agent: n.Agent, Text: text, At: now, Images: imgs, Sent: n.Sent}},
	}
	err = changeThreads(id, func(ts []Thread) ([]Thread, error) {
		if len(ts) >= MaxThreads {
			return nil, &CommentError{Code: "upstream_error", Message: fmt.Sprintf("an artifact keeps at most %d threads; resolve or delete some", MaxThreads)}
		}
		return append(ts, t), nil
	})
	return t, err
}

// Reply adds a comment to thread tid; agent names the agent that wrote
// it, if one did.
func Reply(id, tid, author, agent, text string, sent bool) (Comment, error) {
	return ReplyWithImages(id, tid, author, agent, text, sent, nil)
}

// ReplyWithImages adds a comment with optional image attachments to thread tid.
func ReplyWithImages(id, tid, author, agent, text string, sent bool, images []string) (Comment, error) {
	text, err := CheckCommentText(text)
	if err != nil {
		return Comment{}, err
	}
	imgs, err := checkCommentImages(id, images)
	if err != nil {
		return Comment{}, err
	}
	c := Comment{ID: "c_" + randomID(), Author: author, Agent: agent, Text: text, At: time.Now().UTC(), Images: imgs, Sent: sent}
	err = changeThreads(id, func(ts []Thread) ([]Thread, error) {
		i := threadAt(ts, tid)
		if i < 0 {
			return nil, notFound("thread")
		}
		if len(ts[i].Comments) >= MaxReplies {
			return nil, &CommentError{Code: "upstream_error", Message: fmt.Sprintf("a thread keeps at most %d comments", MaxReplies)}
		}
		ts[i].Comments = append(ts[i].Comments, c)
		if agent == "" && ts[i].Resolved {
			// a person writing in a resolved thread opens it again
			ts[i].Resolved = false
		}
		return ts, nil
	})
	return c, err
}

// EditComment updates the text of an existing human comment in thread tid.
func EditComment(id, tid, cid, author, text string) (Comment, error) {
	text, err := CheckCommentText(text)
	if err != nil {
		return Comment{}, err
	}
	var updated Comment
	err = changeThreads(id, func(ts []Thread) ([]Thread, error) {
		i := threadAt(ts, tid)
		if i < 0 {
			return nil, notFound("thread")
		}
		j := slices.IndexFunc(ts[i].Comments, func(c Comment) bool { return c.ID == cid })
		if j < 0 {
			return nil, notFound("comment")
		}
		cm := ts[i].Comments[j]
		if cm.Agent != "" || (cm.Author != "" && cm.Author != author) {
			return nil, &CommentError{Code: "not_granted", Message: "only your own comments can be edited"}
		}
		now := time.Now().UTC()
		cm.Text = text
		cm.Edited = &now
		ts[i].Comments[j] = cm
		updated = cm
		return ts, nil
	})
	return updated, err
}

// Resolve marks thread tid resolved, or open again.
func Resolve(id, tid string, resolved bool) error {
	return changeThreads(id, func(ts []Thread) ([]Thread, error) {
		i := threadAt(ts, tid)
		if i < 0 {
			return nil, notFound("thread")
		}
		ts[i].Resolved = resolved
		return ts, nil
	})
}

// DeleteThread deletes thread tid and every comment in it.
func DeleteThread(id, tid string) error {
	return changeThreads(id, func(ts []Thread) ([]Thread, error) {
		i := threadAt(ts, tid)
		if i < 0 {
			return nil, notFound("thread")
		}
		return slices.Delete(ts, i, i+1), nil
	})
}

// DeleteComment deletes one comment of thread tid; the thread goes with
// its last.
func DeleteComment(id, tid, cid string) error {
	return changeThreads(id, func(ts []Thread) ([]Thread, error) {
		i := threadAt(ts, tid)
		if i < 0 {
			return nil, notFound("thread")
		}
		j := slices.IndexFunc(ts[i].Comments, func(c Comment) bool { return c.ID == cid })
		if j < 0 {
			return nil, notFound("comment")
		}
		ts[i].Comments = slices.Delete(ts[i].Comments, j, j+1)
		if len(ts[i].Comments) == 0 {
			return slices.Delete(ts, i, i+1), nil
		}
		return ts, nil
	})
}

// SetRun records an agent's run on thread tid; nil clears it.
func SetRun(id, tid string, r *Run) error {
	return changeThreads(id, func(ts []Thread) ([]Thread, error) {
		i := threadAt(ts, tid)
		if i < 0 {
			return nil, notFound("thread")
		}
		if r.unended() {
			r.By = me()
		}
		ts[i].Run = r
		return ts, nil
	})
}

// GetThread is thread tid.
func GetThread(id, tid string) (Thread, error) {
	ts, err := readThreads(id)
	if err != nil {
		return Thread{}, err
	}
	i := threadAt(ts, tid)
	if i < 0 {
		return Thread{}, notFound("thread")
	}
	ts[i].Run = ts[i].Run.shown()
	return ts[i], nil
}

// randomID is 80 random bits in lowercase base32.
func randomID() string { return newID()[:16] }
