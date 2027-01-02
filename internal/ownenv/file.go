package ownenv

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// fileSuffix names a file that holds a variable's value, as Docker's
// secrets are given: MAGPIE_WEB_KEY_FILE=/run/secrets/web_key. The value
// is then in no environment at all, and not in what `docker inspect`
// prints (#12249).
const fileSuffix = "_FILE"

// fileMost is more than any of these values needs: a path that names
// something else, a device or a log, isn't read whole.
const fileMost = 64 << 10

// fromFile is name's value out of the file name_FILE names, and whether it
// names one. v is what name itself was set to: the two at once say two
// things. Set to nothing counts as not set, which is what a compose file's
// ${VAR:-} leaves.
func fromFile(name, v string) (string, bool, error) {
	path := os.Getenv(name + fileSuffix)
	if path == "" {
		return "", false, nil
	}
	if v != "" {
		return "", false, fmt.Errorf("%s and %s are both set: set one of them", name, name+fileSuffix)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false, fmt.Errorf("%s: %w", name+fileSuffix, err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, fileMost+1))
	if err != nil {
		return "", false, fmt.Errorf("%s: %w", name+fileSuffix, err)
	}
	if len(b) > fileMost {
		return "", false, fmt.Errorf("%s: %s is larger than %d KB", name+fileSuffix, path, fileMost>>10)
	}
	// an editor and echo end a file with a line end, which is no part of it
	got := strings.TrimRight(string(b), "\r\n")
	if got == "" {
		return "", false, fmt.Errorf("%s: %s is empty", name+fileSuffix, path)
	}
	return got, true, nil
}
