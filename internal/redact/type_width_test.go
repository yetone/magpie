package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

// iwinux on Discord: a tool's result held this Rust file's head, and
// AtomicU64 went to the vendor as {{SECRET_b63dthfq}}, the local model
// having taken it for a secret. The block as the reporter posted it.
const iwinuxRust = `use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::HashMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, RwLock};
use tokio::sync::Notify;
use tokio_util::sync::CancellationToken;
`

func iwinuxBody() []byte {
	body, _ := json.Marshal(map[string]any{"model": "claude-opus-4-5", "messages": []any{
		map[string]any{"role": "user", "content": "read src/lib.rs"},
		map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "toolu_1", "name": "Read", "input": map[string]any{"file_path": "src/lib.rs"}}}},
		map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": iwinuxRust}}},
	}})
	return body
}

// A type's name that ends in its width is no secret, whatever the local
// model takes it for: the reporter's AtomicU64 in the tool's result, and
// its kind in a message and in a tool call's arguments.
func TestTypeWidthNamesAreNoSecret(t *testing.T) {
	Forget()
	defer Forget()
	o := Options{Secrets: true, Personal: true, Model: scoredModel("AtomicU64")}
	out, n := MaskJSON(iwinuxBody(), o)
	if n != 0 || strings.Contains(string(out), "{{SECRET_") || !strings.Contains(string(out), "{AtomicU64, Ordering}") {
		t.Errorf("the reporter's file: %d masked: %s", n, out)
	}
	for _, v := range []string{
		"AtomicU64", "AtomicI32", "AtomicUsize", "NonZeroU64", "NonZeroI128", // Rust
		"HmacSha256", "ParseInt32", "ReadUint16", "readUint16", "FromUtf8", "EncodeBase64", "Float128", // a type's name, or a function's
		"DecodeH264", "ParseX509", "ComputeCrc32", // a codec's, a standard's, a check's
	} {
		for _, s := range []string{"let n = " + v + "::new(0);", "a field of type " + v + " here", `{"type": "` + v + `"}`} {
			if text, args := secretOut(t, v, s); !text || !args {
				t.Errorf("%q in %q is a type's name, yet it was masked (text kept %v, arguments kept %v)", v, s, text, args)
			}
		}
	}
}

// Such a name is a password still where one goes, and a word with a
// width after it that names no type, or a key's run of letters and
// digits of the same length, is no such name.
func TestTypeWidthShapedSecretsMasked(t *testing.T) {
	for _, c := range []struct{ v, s string }{
		{"AtomicU64", "the root password is AtomicU64"},
		{"NonZeroU32", `{"db": {"password": "NonZeroU32"}}`},
		{"HmacSha256", "curl -u admin:HmacSha256 https://api.acme.io"},
	} {
		if text, args := secretOut(t, c.v, c.s); text || args {
			t.Errorf("%q in %q went out (text %v, arguments %v)", c.v, c.s, text, args)
		}
	}
	for _, v := range []string{
		"Password64", "Sunshine32", "Monkey256", "Dragon128", "Welcome8", "Football16", // a word, then a width
		"Welcome1", "Password123", "Spring2026", "Summer2016", // digits at its end
		"QxWvZpU64", "TkRmVqWU64", "Xk9mQ2vR7pL4", "Pw7nK4xQ9rTe", // a key's run
	} {
		if text, args := secretOut(t, v, "use "+v+" to sign in"); text || args {
			t.Errorf("%q went out as a type's name (text %v, arguments %v)", v, text, args)
		}
	}
}

// What a running magpie had remembered of such a name, the model alone
// having taken it for a secret (the reporter's {{SECRET_b63dthfq}}), is
// not masked again as known where no password goes.
func TestKnownTypeWidthNameGoesAsWritten(t *testing.T) {
	Forget()
	defer Forget()
	p := placeholder("SECRET", "AtomicU64")
	noteScores("AtomicU64", []span{{0, len("AtomicU64"), "SECRET", ByModel, 0.93, false, knownByUnknown, ""}})
	o := Options{Secrets: true, Personal: true, Model: scoredModel()}
	if out, n := MaskJSON(iwinuxBody(), o); n != 0 || strings.Contains(string(out), p) {
		t.Errorf("as known: %d masked: %s", n, out)
	}
	if out, _ := Mask("the root password is AtomicU64", o); strings.Contains(out, "AtomicU64") {
		t.Errorf("as known where a password goes: %q", out)
	}
}
