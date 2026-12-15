//go:build !unix

package applog

import "os"

// Without inodes rotation is only seen when the file shrinks (offset past its end).
func fileIdent(os.FileInfo) string { return "file" }
