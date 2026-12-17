//go:build darwin && cgo

package defaultapp

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit -framework UniformTypeIdentifiers
#import <AppKit/AppKit.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#include <stdlib.h>
#include <string.h>

static char *scarpDup(NSString *s) {
	if (s == nil) return NULL;
	return strdup([s UTF8String]);
}

static char *scarpTypeForExt(const char *ext) {
	@autoreleasepool {
		UTType *t = [UTType typeWithFilenameExtension:[NSString stringWithUTF8String:ext]];
		return t == nil ? NULL : scarpDup(t.identifier);
	}
}

static char *scarpDefaultAppFor(const char *uti) {
	@autoreleasepool {
		UTType *t = [UTType typeWithIdentifier:[NSString stringWithUTF8String:uti]];
		if (t == nil) return NULL;
		NSURL *app = [[NSWorkspace sharedWorkspace] URLForApplicationToOpenContentType:t];
		return app == nil ? NULL : scarpDup(app.path);
	}
}

static char *scarpBundlePath(void) {
	@autoreleasepool {
		return scarpDup([[NSBundle mainBundle] bundlePath]);
	}
}

// Returns NULL on success, else the error text. Blocks until macOS answers: it may ask the
// user to confirm first.
static char *scarpSetDefault(const char *uti) {
	@autoreleasepool {
		UTType *t = [UTType typeWithIdentifier:[NSString stringWithUTF8String:uti]];
		if (t == nil) return strdup("unknown content type");
		NSURL *app = [[NSBundle mainBundle] bundleURL];
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		__block char *errText = NULL;
		[[NSWorkspace sharedWorkspace] setDefaultApplicationAtURL:app
		                                       toOpenContentType:t
		                                       completionHandler:^(NSError *err) {
			if (err != nil) errText = scarpDup(err.localizedDescription);
			dispatch_semaphore_signal(done);
		}];
		long timedOut = dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 300 * NSEC_PER_SEC));
		dispatch_release(done); // the handler's block holds its own reference
		if (timedOut != 0) return strdup("macOS did not answer");
		return errText;
	}
}
*/
import "C"

import (
	"errors"
	"strings"
	"unsafe"
)

type macPlatform struct{}

func newPlatform() platform { return macPlatform{} }

func goString(c *C.char) string {
	if c == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(c))
	return C.GoString(c)
}

func (macPlatform) supported() bool { return true }

func (macPlatform) viaSystemSettings() bool   { return false }
func (macPlatform) register() error           { return nil }
func (macPlatform) openSystemSettings() error { return nil }

func (macPlatform) appBundle() string {
	p := goString(C.scarpBundlePath())
	if !strings.HasSuffix(p, ".app") {
		return ""
	}
	return p
}

func (macPlatform) typeForExt(ext string) string {
	c := C.CString(ext)
	defer C.free(unsafe.Pointer(c))
	return goString(C.scarpTypeForExt(c))
}

func (macPlatform) defaultAppFor(uti string) string {
	c := C.CString(uti)
	defer C.free(unsafe.Pointer(c))
	return goString(C.scarpDefaultAppFor(c))
}

func (macPlatform) setDefault(uti string) error {
	c := C.CString(uti)
	defer C.free(unsafe.Pointer(c))
	if msg := goString(C.scarpSetDefault(c)); msg != "" {
		return errors.New(msg)
	}
	return nil
}
