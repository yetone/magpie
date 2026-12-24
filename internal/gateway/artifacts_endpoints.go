package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/artifact"
)

// Endpoints API (POST /a/{ref}/_api/endpoints): runs an artifact's declared
// OpenAPI endpoint handler inside an isolated moejs sandbox with db access.

type artifactEndpointCall struct {
	Token      string                      `json:"t"`
	Method     string                      `json:"method"`
	Path       string                      `json:"path"`
	Query      map[string]string           `json:"query,omitempty"`
	Headers    map[string]string           `json:"headers,omitempty"`
	Body       any                         `json:"body,omitempty"`
	BodyBase64 string                      `json:"bodyBase64,omitempty"`
	FormFields map[string]string           `json:"formFields,omitempty"`
	FormFiles  []artifact.EndpointFormFile `json:"formFiles,omitempty"`
}

func (s *Server) artifactEndpoints(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, artifactAPIBody+1))
	if err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusBadRequest, "unavailable", err.Error())
		return
	}
	if len(body) > artifactAPIBody {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusRequestEntityTooLarge, "invalid_request", "request exceeds 1 MiB")
		return
	}
	var c artifactEndpointCall
	if err := json.Unmarshal(body, &c); err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusBadRequest, "invalid_request", "call isn't JSON: "+err.Error())
		return
	}
	a, n, ok := artifactAPIOpen(w, r, c.Token, "endpoints")
	if !ok {
		return
	}
	who, err := artifact.LocalViewer()
	if err != nil {
		artifactAPIError(w, http.StatusInternalServerError, "unavailable", err.Error())
		return
	}
	res, err := artifact.InvokeEndpoint(r.Context(), a.ID, n, artifact.EndpointRequest{
		Method:     c.Method,
		Path:       c.Path,
		Query:      c.Query,
		Headers:    c.Headers,
		Body:       c.Body,
		BodyBase64: c.BodyBase64,
		FormFields: c.FormFields,
		FormFiles:  c.FormFiles,
	}, who)
	if err != nil {
		code := "tool_error"
		status := http.StatusBadGateway
		msg := err.Error()
		if k, rest, found := strings.Cut(msg, ": "); found {
			switch k {
			case "invalid_request":
				code, status, msg = "invalid_request", http.StatusBadRequest, rest
			case "not_granted":
				code, status, msg = "not_granted", http.StatusForbidden, rest
			case "tool_error":
				code, status, msg = "tool_error", http.StatusBadGateway, rest
			}
		}
		artifactAPIError(w, status, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
