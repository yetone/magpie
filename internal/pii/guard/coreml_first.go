package guard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/pii/guard/coreml"
	"github.com/yetone/magpie/internal/proc"
)

// The first time the program is opened, CoreML compiles it for this Mac
// inside the process, once for the model and once for its plan, and keeps
// some 60 MB for as long as the process runs. What it compiled goes to the
// system's cache, and a process that finds it there needs about 10 MB. So
// the first opening is done by a process of its own (OpenCommand), which
// ends, and magpie opens the program after it.
//
// The cache is the app's, by its bundle id: a new version of the app finds
// what the last one compiled, and only a new copy of the program is
// compiled again. An executable outside an app has it compiled anew each
// time it changes. OpenCommand is run for each build either way: with the
// cache filled it takes about .1 s.

// OpenCommand is the command of magpie that opens the program at the path
// it is given, writes the device its plan names and ends (OpenMain).
const OpenCommand = "coreml-open-helper"

// OpenWith is the executable run with OpenCommand: magpie's own, as what
// CoreML keeps is for the program that asked. "" opens in this process
// alone, as a test's binary does.
var OpenWith string

// OpenMain is OpenCommand's process: its exit code.
func OpenMain(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage:", OpenCommand, "<program>")
		return 2
	}
	m, err := coreml.Open(args[0], "")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println(m.Device)
	return 0
}

// openFirst runs OpenCommand; a var for tests.
var openFirst = func(program string) (device string, err error) {
	// it takes about 4 s on an M4 Pro, longer on a busy or older Mac
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := proc.CommandContext(ctx, OpenWith, OpenCommand, program).Output()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
	}
	return strings.TrimSpace(string(out)), err
}

// openFirstFailed is set once OpenCommand failed: this process opens the
// program itself from then on.
var openFirstFailed atomic.Bool

// openedMost is how many builds are remembered: the app, a build of the
// user's own and the command line may share the model's folder.
const openedMost = 8

// openedBefore has the program at path opened by another process of this
// build if none has yet, and gives the device its plan named, "" when it
// isn't known.
func openedBefore(path string) (device string) {
	if openFirstFailed.Load() {
		return ""
	}
	key, err := openedKey(path)
	if err != nil { // OpenWith is "", or gone
		return ""
	}
	// beside the program: compiling another one clears the folder, and
	// this with it
	file := filepath.Join(filepath.Dir(path), "opened")
	b, _ := os.ReadFile(file) // unreadable: opened again
	// a build whose plan names no device (before macOS 14.4) ends in a tab
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	for _, l := range lines {
		if k, d, ok := strings.Cut(l, "\t"); ok && k == key {
			return d
		}
	}
	if device, err = openFirst(path); err != nil {
		openFirstFailed.Store(true)
		log.Println("pii: opening the CoreML program in a process of its own:", err)
		return ""
	}
	if len(b) == 0 {
		lines = nil
	}
	lines = append(lines, key+"\t"+device)
	lines = lines[max(0, len(lines)-openedMost):]
	if err := edit.WriteAtomic(file, []byte(strings.Join(lines, "\n")+"\n")); err != nil {
		log.Println("pii: noting that the CoreML program was opened:", err)
	}
	return device
}

// openedKey names what CoreML's cache is for: the build that opens the
// program, the program's copy and the system.
func openedKey(path string) (string, error) {
	exe, err := os.Stat(OpenWith)
	if err != nil {
		return "", err
	}
	mil, err := os.Stat(filepath.Join(path, "model.mil"))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\n%d\n%d\n%s\n%d\n%s\n", OpenWith, exe.Size(), exe.ModTime().UnixNano(),
		path, mil.ModTime().UnixNano(), coreml.System()))
	return hex.EncodeToString(sum[:16]), nil
}
