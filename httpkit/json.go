package httpkit

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// ReadJSON decodes the request body as JSON into type T.
func ReadJSON[T any](r *http.Request) (T, error) {
	var v T
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		return v, fmt.Errorf("httpkit: invalid JSON: %w", err)
	}
	return v, nil
}

// WriteJSON encodes data as JSON and writes it to the response.
func WriteJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// WriteError writes a JSON error response in the format {"error": "message"}.
func WriteError(w http.ResponseWriter, status int, message string) {
	WriteJSON(w, status, map[string]string{"error": message})
}
