// Package keyringerr turns errors from the system keychain into text a user can act on.
package keyringerr

import (
	"errors"
	"runtime"
	"strings"
)

// Wrap explains a failed keychain write. On Linux the keychain is the Secret Service (usually
// gnome-keyring): its D-Bus errors ("failed to unlock correct collection
// '/org/freedesktop/secrets/aliases/default'") don't say that the keyring is simply locked or
// not running, which is the usual cause on a window-manager desktop.
func Wrap(err error) error { return wrap(runtime.GOOS, err) }

func wrap(goos string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if goos == "linux" && (strings.Contains(msg, "org.freedesktop.secrets") ||
		strings.Contains(msg, "unlock") || strings.Contains(msg, "Secret Service") ||
		strings.Contains(msg, "DBUS_SESSION_BUS_ADDRESS")) {
		return errors.New("the system keyring is locked or not running. Scarp keeps tokens " +
			"in the Secret Service keyring (gnome-keyring or KWallet): start it, unlock it " +
			"and try again (" + msg + ")")
	}
	return err
}
