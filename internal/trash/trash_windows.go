//go:build windows

package trash

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procSHFileOperation = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

// shFileOpStruct is SHFILEOPSTRUCTW as laid out on 64-bit Windows.
type shFileOpStruct struct {
	hwnd                 uintptr
	wFunc                uint32
	pFrom                *uint16
	pTo                  *uint16
	fFlags               uint16
	fAnyOperationsAbort  int32
	hNameMappings        uintptr
	lpszProgressTitleStr *uint16
}

const (
	foDelete          = 0x0003
	fofNoConfirmation = 0x0010
	fofAllowUndo      = 0x0040
	// Some drives have no Recycle Bin and Windows would delete at once: it asks first.
	fofWantNukeWarning = 0x4000
)

func move(path string) error {
	from, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0) // the list of paths ends with an empty one
	op := shFileOpStruct{
		wFunc:  foDelete,
		pFrom:  &from[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofWantNukeWarning,
	}
	if ret, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op))); ret != 0 { //nolint:gosec // G103: Win32 struct by pointer
		return fmt.Errorf("the Recycle Bin refused the item (code 0x%x)", ret)
	}
	if op.fAnyOperationsAbort != 0 {
		return errors.New("canceled")
	}
	return nil
}
