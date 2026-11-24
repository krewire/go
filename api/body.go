package api

import (
	"encoding/json"
	"errors"
	"net/http"
)

// MaxJSONBodyBytes caps JSON request bodies on control-plane endpoints at 1 MiB.
// Oversized streams are rejected before they can be decoded into memory.
const MaxJSONBodyBytes int64 = 1 << 20

// MaxWebhookBodyBytes caps git webhook payloads at 2 MiB. Push payloads are
// larger than control-plane requests but must still stay bounded.
const MaxWebhookBodyBytes int64 = 2 << 20

// ErrRequestTooLarge reports that a request body exceeded its configured cap.
var ErrRequestTooLarge = errors.New("request body too large")

// decodeJSONBody decodes a size-limited JSON request body into dst. It returns
// ErrRequestTooLarge when the cap is exceeded so callers can answer HTTP 413
// instead of silently truncating the payload.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBodyBytes)

	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return ErrRequestTooLarge
		}
		return err
	}
	return nil
}

// writeDecodeError maps a body decoding failure to 413 or 400.
func writeDecodeError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrRequestTooLarge) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
		return
	}
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
}
