//go:build unix

package applog

import (
	"fmt"
	"os"
	"syscall"
)

func fileIdent(st os.FileInfo) string {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", s.Dev, s.Ino)
	}
	return ""
}
