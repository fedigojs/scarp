//go:build darwin && cgo

package trash

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

// Returns NULL on success, else the error text (freed by the caller).
static char *scarpTrash(const char *path) {
	@autoreleasepool {
		NSFileManager *fm = [NSFileManager defaultManager];
		NSString *p = [fm stringWithFileSystemRepresentation:path length:strlen(path)];
		NSError *err = nil;
		if ([fm trashItemAtURL:[NSURL fileURLWithPath:p] resultingItemURL:nil error:&err]) return NULL;
		const char *msg = err == nil ? NULL : [[err localizedDescription] UTF8String];
		return strdup(msg == NULL ? "macOS refused to move the item" : msg);
	}
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

func move(path string) error {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	if msg := C.scarpTrash(cPath); msg != nil {
		defer C.free(unsafe.Pointer(msg))
		return errors.New(C.GoString(msg))
	}
	return nil
}
