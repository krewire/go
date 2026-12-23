package app

// ProvideValue registers an already-constructed value of type T as a singleton.
func ProvideValue[T any](c *Container, val T) {
	Singleton[T](c, func() T { return val })
}

// MustResolve resolves T from c and panics on error (intended for startup wiring).
func MustResolve[T any](c *Container) T {
	val, err := Resolve[T](c)
	if err != nil {
		panic(err)
	}
	return val
}
