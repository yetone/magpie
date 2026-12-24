package agent

import (
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

// Codex's voice chat with magpie as its provider (xiax0603 on X, #4417:
// "unexpected status 404 Not Found: realtime websocket handshake failed").
//
// The app sets the call up on the ChatGPT backend with its own sign-in, and
// Codex then joins it by a WebSocket at https://api.openai.com/v1, whatever
// its provider's base_url says, signed with the provider's credentials
// (codex-rs/core/src/realtime_conversation.rs, prepare_realtime_start).
// With model_provider = "magpie" those are magpie's own key, which OpenAI
// doesn't know. experimental_realtime_ws_base_url is where Codex joins
// instead, the key its own error text names for a provider that is a
// gateway (realtime_client_setup in core/src/client.rs): magpie's gateway,
// which joins the call on Codex's ChatGPT sign-in (gateway.codexVoice).
//
// Beside the sign-in (openai_base_url alone) Codex signs the call itself
// and needs nothing here, so it is written only while magpie is Codex's
// provider.

// codexVoiceKey is the key of Codex's config; codexVoiceMark is where the
// stash keeps the value magpie wrote there, which follows it as an agent is
// set again on another key (wiredAt, setAgain). Another value is the
// user's.
const (
	codexVoiceKey  = "experimental_realtime_ws_base_url"
	codexVoiceMark = "codex.voice" + wiredAt
)

// codexVoiceURL is what magpie writes for the gateway at gw: with the local
// key first in the path while one is asked here (keyPathAt), as a thread on
// Codex's built-in provider sends its ChatGPT sign-in as its bearer. It
// ends in /realtime because Codex makes /live of that at any path, and of a
// bare /v1 only when nothing is before it (normalize_realtime_path, the
// same from 0.163.0 to 0.181.0-alpha.3).
func codexVoiceURL(gw string) string { return keyedV1(gw) + "/realtime" }

// codexVoiceAt says u is a value magpie writes for a gateway of this
// computer, for a config whose mark is gone (TakeLeftovers).
func codexVoiceAt(u string) bool {
	rest, ok := strings.CutPrefix(u, gateway.URL()+"/")
	if !ok {
		return false
	}
	if seg, after, ok := strings.Cut(rest, "/"); ok && gateway.LocalKeySegment(seg) {
		rest = after
	}
	return rest == "v1/realtime"
}

// codexVoiceSync has the Codex config at path send a voice call's WebSocket
// to magpie while magpie is its provider there, and takes that out once it
// isn't. A Codex that reaches the gateway from another machine is left as
// it is: the call is joined on this computer's Codex sign-in, which such a
// caller may not use (gateway.voiceRefused).
func codexVoiceSync(at place, path string, provider bool) error {
	want := ""
	if provider && !onAnotherMachine(at.gw()) {
		want = codexVoiceURL(at.gw())
	}
	mark := at.key(codexVoiceMark)
	was := at.stashShared()[mark]
	cur, set := edit.GetTOMLTop(path, codexVoiceKey)
	switch {
	case set && (was == "" || cur != was):
		// the user's own, or changed by them since
		if was != "" {
			at.forget(mark)
		}
		return nil
	case !set && want == "":
		if was != "" {
			at.forget(mark)
		}
		return nil
	case set && cur == want:
		return nil
	case want == "":
		// the mark goes once the key is seen gone: forgotten here, a
		// config put back as it was (edit.Atomically, by what fails after
		// this) would hold magpie's value as the user's, for good
		return edit.DelTOMLTop(path, codexVoiceKey)
	}
	// marked first: written with no mark it would read as the user's, and
	// never be taken out again
	if err := at.stashSave(mark, want, func(err error) error { return err }); err != nil {
		return err
	}
	if err := edit.SetTOMLTop(path, edit.KV{Path: codexVoiceKey, Value: want}); err != nil {
		at.stash(map[string]string{mark: was})
		return err
	}
	return nil
}
