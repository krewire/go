package http

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"pkg.krewire.com/go/web/router"
)

// AppError represents a structured application-level error mapped to HTTP status
// codes by controllers and the error handler boundary.
type AppError struct {
	Status int
	Code   string
	Title  string
	Detail string
	Fields any
	Err    error
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return e.Detail
	}
	if e.Title != "" {
		return e.Title
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return http.StatusText(e.Status)
}

func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func BadRequest(detail string, err error) *AppError {
	return &AppError{Status: http.StatusBadRequest, Code: "bad_request", Title: "Bad Request", Detail: detail, Err: err}
}

func Unauthorized(detail string, err error) *AppError {
	return &AppError{Status: http.StatusUnauthorized, Code: "unauthorized", Title: "Unauthorized", Detail: detail, Err: err}
}

func Forbidden(detail string, err error) *AppError {
	return &AppError{Status: http.StatusForbidden, Code: "forbidden", Title: "Forbidden", Detail: detail, Err: err}
}

func NotFound(detail string, err error) *AppError {
	return &AppError{Status: http.StatusNotFound, Code: "not_found", Title: "Not Found", Detail: detail, Err: err}
}

func Conflict(detail string, err error) *AppError {
	return &AppError{Status: http.StatusConflict, Code: "conflict", Title: "Conflict", Detail: detail, Err: err}
}

func Unprocessable(detail string, fields any) *AppError {
	var err error
	if e, ok := fields.(error); ok {
		err = e
	}
	return &AppError{Status: http.StatusUnprocessableEntity, Code: "validation_error", Title: "Unprocessable Entity", Detail: detail, Fields: fields, Err: err}
}

func InternalError(detail string, err error) *AppError {
	return &AppError{Status: http.StatusInternalServerError, Code: "internal_error", Title: "Internal Server Error", Detail: detail, Err: err}
}

// Handler processes a typed Request/Response pair and returns an error to be
// handled by the centralized ErrorHandler.
type Handler func(req *Request, res *Response) error

// Adapt converts a Handler into a router.HandlerFunc backed by errH.
func Adapt(h Handler, errH ErrorHandler) router.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request, params router.Params) {
		req := NewRequest(r, params)
		res := NewResponse(w, r)
		err := h(req, res)
		if err == nil || res.Written() {
			return
		}
		var appErr *AppError
		if errors.As(err, &appErr) {
			if appErr.Status >= 500 && errH != nil {
				errH.Handle(w, r, appErr.Status, appErr, "")
				return
			}
			_ = res.Problem(appErr.Status, appErr.Title, appErr.Detail, appErr.Fields)
			return
		}
		if errH != nil {
			errH.Handle(w, r, http.StatusInternalServerError, err, "")
			return
		}
		http.Error(w, fmt.Sprintf("internal error (%s)", strconv.Itoa(http.StatusInternalServerError)), http.StatusInternalServerError)
	}
}

// Use appends global middleware onto the Kernel router.
func (k *Kernel) Use(mw ...router.Middleware) {
	if k == nil || k.Router == nil {
		return
	}
	for _, m := range mw {
		if m != nil {
			k.Router.Use(m)
		}
	}
}
