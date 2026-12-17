//go:build windows

package defaultapp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	modShlwapi            = windows.NewLazySystemDLL("shlwapi.dll")
	procAssocQueryStringW = modShlwapi.NewProc("AssocQueryStringW")
	modShell32            = windows.NewLazySystemDLL("shell32.dll")
	procSHChangeNotify    = modShell32.NewProc("SHChangeNotify")
)

const (
	assocStrFriendlyAppName = 4
	shcneAssocChanged       = 0x08000000
)

type winPlatform struct {
	// keyPrefix is put before every key (tests write under a throwaway key).
	keyPrefix string
}

func newPlatform() platform { return winPlatform{} }

func (winPlatform) supported() bool         { return true }
func (winPlatform) viaSystemSettings() bool { return true }

func (winPlatform) appBundle() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe
}

// typeForExt: Windows keys defaults by extension.
func (winPlatform) typeForExt(ext string) string { return "." + ext }

// defaultAppFor returns Scarp's exe when the user picked Scarp for ext, else the name of the
// app that opens it.
func (p winPlatform) defaultAppFor(ext string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\`+ext+`\UserChoice`, registry.QUERY_VALUE)
	if err == nil {
		progID, _, _ := k.GetStringValue("ProgId")
		_ = k.Close()
		exe := p.appBundle()
		if progID == winProgID || strings.EqualFold(progID, `Applications\`+winExeName(exe)) {
			return exe
		}
	}
	return friendlyAppName(ext)
}

func friendlyAppName(ext string) string {
	extPtr, err := windows.UTF16PtrFromString(ext)
	if err != nil {
		return ""
	}
	const size = 260
	buf := make([]uint16, size)
	n := uint32(size)
	//nolint:gosec // G103: the Win32 call takes pointers to these buffers.
	r, _, _ := procAssocQueryStringW.Call(0, assocStrFriendlyAppName, uintptr(unsafe.Pointer(extPtr)), 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r != 0 { // S_OK
		return ""
	}
	return windows.UTF16ToString(buf)
}

func (winPlatform) setDefault(string) error {
	return errors.New("default apps are chosen in Windows Settings")
}

func (p winPlatform) register() error {
	exe := p.appBundle()
	if exe == "" {
		return errors.New("cannot find Scarp's exe")
	}
	if err := writeRegistration(p.keyPrefix, windowsRegistration(exe)); err != nil {
		return err
	}
	// Explorer caches file associations: tell it they changed.
	_, _, _ = procSHChangeNotify.Call(shcneAssocChanged, 0, 0, 0)
	return nil
}

func writeRegistration(prefix string, values []regValue) error {
	for _, v := range values {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, prefix+v.Key, registry.SET_VALUE|registry.QUERY_VALUE)
		if err != nil {
			return err
		}
		if cur, _, err := k.GetStringValue(v.Name); err != nil || cur != v.Value {
			err = k.SetStringValue(v.Name, v.Value)
			if err != nil {
				_ = k.Close()
				return err
			}
		}
		_ = k.Close()
	}
	return nil
}

// openSystemSettings opens Scarp's page in Settings > Default apps (Windows 11), or the Default
// apps page (Windows 10 ignores the parameter).
func (winPlatform) openSystemSettings() error {
	uri, err := windows.UTF16PtrFromString("ms-settings:defaultapps?registeredAppUser=" + winAppName)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("open")
	return windows.ShellExecute(0, verb, uri, nil, nil, windows.SW_SHOWNORMAL)
}
