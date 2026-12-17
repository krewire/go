package help

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
)

// maxBody bounds API request bodies.
const maxBody = 16 << 10

// HTTPStatus maps service errors: invalid input 422, unknown article 404,
// disabled feature 404, rate limit 429, superadmin required 403, store
// failures 503, anything else 500.
func HTTPStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, ErrInvalidInput):
		return http.StatusUnprocessableEntity
	case errors.Is(err, ErrUnknownArticle), errors.Is(err, ErrDisabled):
		return http.StatusNotFound
	case errors.Is(err, ErrRateLimited):
		return http.StatusTooManyRequests
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, ErrUnavailable):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// Handler serves the public JSON API the static pages call:
//
//	GET  /status                → {"feedback","comments","subscriptions"}
//	POST /feedback              {article, version, helpful, comment}
//	GET  /comments?article=slug → approved comments
//	POST /comments              {article, author, body} (stored pending)
//	POST /subscribe             {email, article | category}
//
// visitor derives the rate-limit key from a request; nil uses VisitorKey of
// the remote IP. Moderation and subscriber lists are Go methods for the
// admin screen, not public endpoints. Mount it under http.StripPrefix.
func (s *Service) Handler(visitor func(*http.Request) string) http.Handler {
	if visitor == nil {
		visitor = func(r *http.Request) string {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				host = r.RemoteAddr
			}
			return VisitorKey(host)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"feedback": s.Feedback != nil, "comments": s.Comments != nil,
			"subscriptions": s.Lists != nil})
	})
	mux.HandleFunc("POST /feedback", func(w http.ResponseWriter, r *http.Request) {
		var f Feedback
		if !decode(w, r, &f) {
			return
		}
		reply(w, s.SubmitFeedback(r.Context(), visitor(r), f), map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /comments", func(w http.ResponseWriter, r *http.Request) {
		cs, err := s.ApprovedComments(r.Context(), r.URL.Query().Get("article"))
		type public struct {
			Author string `json:"author"`
			Body   string `json:"body"`
			At     string `json:"at"`
		}
		out := []public{}
		for _, c := range cs {
			out = append(out, public{c.Author, c.Body, c.At.UTC().Format("2006-01-02T15:04:05Z")})
		}
		reply(w, err, map[string]any{"comments": out})
	})
	mux.HandleFunc("POST /comments", func(w http.ResponseWriter, r *http.Request) {
		var c Comment
		if !decode(w, r, &c) {
			return
		}
		saved, err := s.PostComment(r.Context(), visitor(r), Comment{Article: c.Article, Author: c.Author, Body: c.Body})
		reply(w, err, map[string]any{"id": saved.ID, "status": saved.Status})
	})
	mux.HandleFunc("POST /subscribe", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Email, Article, Category string }
		if !decode(w, r, &in) {
			return
		}
		reply(w, s.Subscribe(r.Context(), visitor(r), in.Email, in.Article, in.Category), map[string]bool{"ok": true})
	})
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return false
	}
	return true
}

func reply(w http.ResponseWriter, err error, ok any) {
	if err != nil {
		code := HTTPStatus(err)
		msg := err.Error()
		if code >= 500 {
			msg = "unavailable" // never leak store errors
		}
		writeJSON(w, code, map[string]string{"error": msg})
		return
	}
	writeJSON(w, http.StatusOK, ok)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
