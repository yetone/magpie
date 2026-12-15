package gateway

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// A sound goes to Codex's ChatGPT backend the way Codex sends one: an
// input_audio part with the recording in audio_url, a data: URL, or a
// file_id (codex-rs protocol/src/models.rs at rust-v0.177.3, ContentItem::
// InputAudio with AudioReference flattened into it). Before, a non-streamed
// Responses request to a Codex account was translated, and the translation
// had no case for input_audio, so gpt-6.3-astra answered 200 for the words
// alone (orfa1017 on X); a Chat client's input_audio reached it as the
// words "[attachment audio/wav]".

// codexAudioAccount is whether p is a Codex ChatGPT account, whose backend
// reads input_audio in Codex's shape.
func codexAudioAccount(p provider.Provider) bool {
	return p.Account != nil && p.Account.Agent == "codex"
}

// codexAudio is a Responses body for a Codex account with each input_audio
// part given as Chat Completions writes one ({"input_audio": {"data",
// "format"}}, as an OpenAI SDK user sends it) rewritten in Codex's own
// shape, {"type": "input_audio", "audio_url": "data:audio/<format>;base64,
// …"}. A part already in Codex's shape, and every other part, stays as it
// came; a body with no such part is returned untouched.
func codexAudio(body []byte) []byte {
	if !bodyHas(body, `"input_audio"`) {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var top struct {
		Input []any `json:"input"`
	}
	if dec.Decode(&top) != nil || len(top.Input) == 0 {
		return body
	}
	changed := false
	for _, it := range top.Input {
		item, ok := it.(map[string]any)
		if !ok {
			continue
		}
		// a message's content, and a tool's output given as parts
		for _, k := range []string{"content", "output"} {
			parts, ok := item[k].([]any)
			if !ok {
				continue
			}
			for i, pt := range parts {
				if a, ok := codexAudioPart(pt); ok {
					parts[i], changed = a, true
				}
			}
		}
	}
	if !changed {
		return body
	}
	return withFields(body, map[string]any{"input": top.Input})
}

// codexAudioPart is pt in Codex's input_audio shape when it is an
// input_audio part in Chat's ({"input_audio": {"data", "format"}}) with
// no audio_url or file_id of its own; false for any other part.
func codexAudioPart(pt any) (map[string]any, bool) {
	o, ok := pt.(map[string]any)
	if !ok || o["type"] != "input_audio" || o["audio_url"] != nil || o["file_id"] != nil {
		return nil, false
	}
	in, ok := o["input_audio"].(map[string]any)
	if !ok {
		return nil, false
	}
	data, _ := in["data"].(string)
	if data == "" {
		return nil, false
	}
	u := data
	if !strings.HasPrefix(data, "data:") {
		format, _ := in["format"].(string)
		u = "data:" + audioType(format) + ";base64," + data
	}
	out := make(map[string]any, len(o))
	for k, v := range o {
		if k != "input_audio" {
			out[k] = v
		}
	}
	out["audio_url"] = u
	return out, true
}

// audioPart is a recording an input_audio part gives, in either shape: a
// data: URL in audio_url, as Codex sends one (to a model its catalog says
// hears, gpt666666 on X: magpie's models among them now), or Chat's
// input_audio {data, format}. false for a part with neither, a file_id
// alone among them: that file is OpenAI's, which no other vendor reads.
// Read so, a recording Codex sends reaches a Gemini, a plugin's model or a
// Codex account that hears it as itself, and is told of in words to any
// other; before, the Responses parser had no case for it and dropped it.
func audioPart(audioURL, data, format string) (Part, bool) {
	if strings.HasPrefix(audioURL, "data:") {
		p := imagePart(audioURL)
		if p.Data != "" && strings.HasPrefix(strings.ToLower(p.MediaType), "audio/") {
			p.Kind = File
			return p, true
		}
		return Part{}, false
	}
	if data == "" {
		return Part{}, false
	}
	if strings.HasPrefix(data, "data:") {
		// a data: URL where the bare base64 goes, as some tools send it;
		// DashScope's docs write one with no type ("data:;base64,…"),
		// whose format says what it is
		if p := imagePart(data); p.Data != "" && p.MediaType == "" {
			return Part{Kind: File, MediaType: audioType(format), Data: p.Data}, true
		}
		return audioPart(data, "", "")
	}
	return Part{Kind: File, MediaType: audioType(format), Data: data}, true
}
