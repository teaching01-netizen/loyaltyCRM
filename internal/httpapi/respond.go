// Package httpapi is the wire: routing, middleware, request decoding and the
// problem+json error shape. Handlers decode, validate, call one service method
// and encode. No business rule lives here.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
)

// maxBodyBytes caps a request body. A JSON payload larger than this is a client
// built against a different contract, not a legitimate request.
const maxBodyBytes = 1 << 20

// problem is the RFC 9457 body plus a stable code the client branches on.
type problem struct {
	Type     string            `json:"type"`
	Title    string            `json:"title"`
	Status   int               `json:"status"`
	Code     string            `json:"code"`
	Detail   string            `json:"detail"`
	Instance string            `json:"instance,omitempty"`
	Fields   map[string]string `json:"fields,omitempty"`
}

// writeProblem turns an error into a response. An unexpected error is logged in
// full by the caller and returned as INTERNAL with the request id, never with
// its own message: a Postgres error or a stack trace must not reach a client.
func writeProblem(w http.ResponseWriter, r *http.Request, err error) {
	e := errs.As(err)
	// Keep the cause for the logger. The response body never carries it.
	if e.Status >= 500 {
		recordCause(r.Context(), err)
	}
	p := problem{
		Type:     "https://checkin.local/errors/" + strings.ToLower(strings.ReplaceAll(string(e.Code), "_", "-")),
		Title:    e.Title,
		Status:   e.Status,
		Code:     string(e.Code),
		Detail:   e.Detail,
		Instance: RequestIDFrom(r.Context()),
		Fields:   e.Fields,
	}

	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(e.Status)
	// Headers are already sent: an encode failure here can only be a
	// disconnected client, and no other response can be sent instead.
	_ = json.NewEncoder(w).Encode(p)
}

// writeJSON encodes a success response.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// Authenticated JSON is never stored by a browser or shared cache
	// (SEC-003): lists may carry student phones for PermStudent editors,
	// and a shared classroom device must not replay them after sign-out.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The status is already written, so this cannot become a problem
		// response. It is logged by the request logger.
		return
	}
}

// decodeStrict reads a JSON body, refuses unknown fields and caps the size. A
// silently ignored field is how data loss happens.
func decodeStrict(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		switch {
		case errors.As(err, &syntaxErr):
			return errs.Validation("That request was not valid JSON.")
		case errors.As(err, &typeErr):
			return errs.FieldValidation(typeErr.Field,
				fmt.Sprintf("%s has the wrong type.", typeErr.Field))
		case errors.Is(err, io.EOF):
			return errs.Validation("That request was empty.")
		case strings.Contains(err.Error(), "unknown field"):
			return errs.Validation("That request contained an unknown field.")
		default:
			return errs.Validation("That request could not be read.")
		}
	}
	// One JSON value per body: a second value or trailing garbage is a
	// client built against a different contract (or a smuggled payload),
	// not something to silently ignore after applying the first.
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errs.Validation("That request contained more than one JSON value.")
	}
	return nil
}

// decodeOptional reads a body when one is present, and accepts an empty body.
func decodeOptional(r *http.Request, dst any) error {
	if r.ContentLength == 0 {
		return nil
	}
	return decodeStrict(r, dst)
}

// pathInt reads a numeric path segment.
func pathInt(r *http.Request, name string) (int64, error) {
	raw := chi.URLParam(r, name)
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		return 0, errs.Validation("That address is not valid.")
	}
	return v, nil
}

// queryInt reads an optional integer query parameter.
func queryInt(r *http.Request, name string) (*int64, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, errs.Validation("That filter is not valid.")
	}
	return &v, nil
}

// queryUUID reads an optional uuid query parameter.
func queryUUID(r *http.Request, name string) (*uuid.UUID, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, errs.FieldValidation(name, "That filter is not a valid identifier.")
	}
	return &id, nil
}

// queryBool reads an optional boolean.
func queryBool(r *http.Request, name string) bool {
	return r.URL.Query().Get(name) == "true" || r.URL.Query().Get(name) == "1"
}

// queryDefault returns a query value or a fallback.
func queryDefault(r *http.Request, name, fallback string) string {
	if v := r.URL.Query().Get(name); v != "" {
		return v
	}
	return fallback
}

// paramOrNotFound reads a path segment as a string.
func paramOrNotFound(r *http.Request, name string) string {
	return chi.URLParam(r, name)
}

// formatEvent writes one SSE frame.
func formatEvent(eventType string, id int64, data []byte) string {
	return "event: " + eventType + "\nid: " + strconv.FormatInt(id, 10) + "\ndata: " + string(data) + "\n\n"
}
