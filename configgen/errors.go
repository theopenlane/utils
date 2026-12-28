package configgen

import "errors"

var (
	// ErrInvalidDefaults is returned when Defaults is not a pointer to a struct
	ErrInvalidDefaults = errors.New("configgen: Defaults must be a pointer to a struct")
	// ErrMissingEnvPrefix is returned when EnvPrefix is empty
	ErrMissingEnvPrefix = errors.New("configgen: EnvPrefix is required")
)
