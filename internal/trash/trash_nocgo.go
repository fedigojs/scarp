//go:build darwin && !cgo

package trash

import "errors"

func move(string) error {
	return errors.New("the Trash is not available in this build")
}
