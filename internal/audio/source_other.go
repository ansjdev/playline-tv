//go:build !linux && !windows

package audio

import (
	"context"
	"errors"
)

type unsupported struct{}

// NewSource on other systems (macOS): capturing the Soloist's sound is not supported yet.
func NewSource(SourceConfig) Source { return unsupported{} }

var errUnsupported = errors.New("captura de som ainda não suportada neste sistema (use Windows, Linux ou Docker num Linux)")

func (unsupported) Prepare(context.Context) ([]string, []string, string, error) {
	return nil, nil, "", errUnsupported
}
func (unsupported) Capture(context.Context, int, func([]byte)) error { return errUnsupported }
func (unsupported) Cleanup()                                         {}

// CheckAudio on unsupported systems.
func CheckAudio(context.Context, SourceConfig) (string, error) { return "", errUnsupported }
