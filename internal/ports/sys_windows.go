//go:build windows

package ports

import "errors"

// osSystem: the Ports panel does not read Windows sockets yet.
type osSystem struct{}

var errUnsupported = errors.New("not supported on Windows yet")

func (osSystem) supported() bool                     { return false }
func (osSystem) sockets() ([]socket, error)          { return nil, errUnsupported }
func (osSystem) processes() (map[int]proc, error)    { return nil, errUnsupported }
func (osSystem) commandLines(_ []int) map[int]string { return map[int]string{} }
func (osSystem) signal(_ int, _ bool) error          { return errUnsupported }
func (osSystem) alive(_ int) bool                    { return false }
func (osSystem) selfPID() int                        { return 0 }
func (osSystem) selfUID() int                        { return -1 }
