package provider

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/proc"
)

// keychainLongScript writes a secret over an item's old one through the
// Security framework: what `security add-generic-password -U` itself does,
// without its limit of 4095 bytes a line (proc.SecurityLine, #9894). An
// item's access list lets any program replace its secret and only the ones
// it names read it, and a replaced secret leaves the list as it was. So
// the item still trusts `security`, which Claude Code, Codex and magpie
// read it through, and osascript, which runs this, can't read it.
//
// It is run by osascript because macOS always has it: magpie's command
// line build has no cgo to call the framework with.
//
//go:embed keychain_long.js
var keychainLongScript string

// errSecItemNotFound is the framework's status for no such item.
const errSecItemNotFound = -25300

// keychainFile is the keychain that is written, "" for the user's own; a
// test puts one it made here.
var keychainFile = ""

// securityPutLong writes a secret too long for `security -i`'s line, with
// the script and the secret on osascript's standard input, so it is on no
// command line either.
//
// An item that isn't there yet is made by `security` first, holding {}
// (what a sign-in file with no sign-in in it holds), so its access list is
// the one `security` gives, and then written over.
//
// Where osascript can't run at all (a managed Mac may block it) the
// secret is given to `security` as an argument: a renewed sign-in that
// isn't kept is lost, as its old refresh token no longer works.
func securityPutLong(ctx context.Context, service, account, secret string) ([]byte, error) {
	status, err := keychainReplace(ctx, service, account, secret)
	if err == nil && status == errSecItemNotFound {
		line, ok := proc.SecurityLine(securityAddArgs(false, service, account, "{}")...)
		if !ok {
			return nil, errors.New("the keychain item's name can't be written")
		}
		// one another app made meanwhile is told by the second try
		_, _ = securityLineRun(ctx, line, "")
		status, err = keychainReplace(ctx, service, account, secret)
	}
	switch {
	case err == nil && status == 0:
		return nil, nil
	case err == nil:
		return nil, fmt.Errorf("the keychain refused it (%d)", status)
	case ctx.Err() != nil:
		return nil, fmt.Errorf("%w (%w)", errKeychainNoAnswer, err)
	}
	return securityOutput(ctx, proc.CommandContext(ctx, "security", securityAddArgs(true, service, account, secret)...), false, secret)
}

// keychainReplace runs keychainLongScript and answers the framework's
// status, 0 for written; an error means osascript gave none.
func keychainReplace(ctx context.Context, service, account, secret string) (int, error) {
	input := map[string][]byte{ // base64, so every byte is kept
		"service": []byte(service), "account": []byte(account), "secret": []byte(secret),
	}
	if keychainFile != "" {
		input["keychain"] = []byte(keychainFile + "\x00") // a C string
	}
	in, err := json.Marshal(input)
	if err != nil {
		return 0, err
	}
	cmd := proc.CommandContext(ctx, "osascript", "-l", "JavaScript", "-")
	cmd.Stdin = strings.NewReader(strings.Replace(keychainLongScript, "INPUT", string(in), 1))
	out, err := proc.OutputOf(cmd)
	if err != nil {
		// not what it printed: that can quote the script
		return 0, errors.New("osascript failed")
	}
	status, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, errors.New("osascript gave no status")
	}
	return status, nil
}
