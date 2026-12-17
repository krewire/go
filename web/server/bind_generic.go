package web

// Bind decodes and validates the request body into a new T value using Go generics.
func Bind[T any](r *Request) (T, error) {
	var out T
	if err := r.Bind(&out); err != nil {
		return out, err
	}
	return out, nil
}
