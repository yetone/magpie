package provider

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
)

// errorTypes are OpenRouter's canonical names for what went wrong, and
// the status each stands for (openrouter.ai/docs/api/reference/
// errors-and-debugging). Its errors carry one beside the client
// protocol's own, coarser type: "invalid_request_error" on Messages is a
// conversation too long, a content policy's refusal and a malformed
// request alike, and a stream's error, its 200 sent already, has no
// status to tell them apart (cxzlw on Discord).
var errorTypes = map[string]int{
	"context_length_exceeded": http.StatusBadRequest,
	"max_tokens_exceeded":     http.StatusBadRequest,
	"token_limit_exceeded":    http.StatusBadRequest,
	"string_too_long":         http.StatusBadRequest,

	"authentication":    http.StatusUnauthorized,
	"permission_denied": http.StatusForbidden,
	"payment_required":  http.StatusPaymentRequired,

	"rate_limit_exceeded":  http.StatusTooManyRequests,
	"provider_overloaded":  http.StatusServiceUnavailable,
	"provider_unavailable": http.StatusBadGateway,

	"invalid_request":     http.StatusBadRequest,
	"invalid_prompt":      http.StatusBadRequest,
	"not_found":           http.StatusNotFound,
	"precondition_failed": http.StatusPreconditionFailed,
	"payload_too_large":   http.StatusRequestEntityTooLarge,
	"unprocessable":       http.StatusUnprocessableEntity,

	"content_policy_violation": http.StatusForbidden,
	"refusal":                  http.StatusForbidden,

	"invalid_image":            http.StatusBadRequest,
	"image_too_large":          http.StatusBadRequest,
	"image_too_small":          http.StatusBadRequest,
	"unsupported_image_format": http.StatusBadRequest,
	"image_not_found":          http.StatusNotFound,
	"image_download_failed":    http.StatusBadRequest,

	"server":   http.StatusInternalServerError,
	"timeout":  http.StatusGatewayTimeout,
	"unmapped": http.StatusInternalServerError,
}

// errorTypePaths are where an error says its canonical type: in the error
// object (Messages), in its metadata (Chat), or beside it on a Responses
// object, as a body or in a stream's event. An error object alone is read
// too.
var errorTypePaths = []string{
	"error.error_type", "error.metadata.error_type",
	"response.error_type", "response.error.error_type", "response.error.metadata.error_type",
	"error_type", "metadata.error_type",
}

// TypedError is the canonical type (errorTypes) an error names in its
// error_type, b being the error object, a body holding one or a stream's
// event, and the status that type stands for. "" and 0 when it names
// none, or one that isn't in the list: a vendor's own error_type is its
// own word, and is left to its message.
func TypedError(b []byte) (name string, status int) {
	if !bytes.Contains(b, []byte(`"error_type"`)) || !jsonread.ValidBytes(b) {
		return "", 0
	}
	for _, path := range errorTypePaths {
		if v := gjson.GetBytes(b, path); v.Type == gjson.String {
			if st := errorTypes[v.Str]; st != 0 {
				return v.Str, st
			}
		}
	}
	return "", 0
}

// SaidTyped is msg, what an error says, with the canonical type b names
// for it (TypedError) after it, where the message doesn't say it: "Provider
// returned error" alone told nobody that the conversation was too long.
// The words go wherever the message goes, into the log, the usage row and
// the error an agent is told in a stream begun already, which keeps no
// other part of the vendor's error. Types that say no more than an error
// does (invalid_request, server, unmapped) aren't added.
func SaidTyped(msg string, b []byte) string {
	name, _ := TypedError(b)
	switch name {
	case "", "invalid_request", "server", "unmapped":
		return msg
	}
	m := strings.ToLower(msg)
	if strings.Contains(m, name) || strings.Contains(m, strings.ReplaceAll(name, "_", " ")) {
		return msg
	}
	if strings.TrimSpace(msg) == "" {
		return name
	}
	return msg + " (" + name + ")"
}
