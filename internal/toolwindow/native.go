package toolwindow

import "github.com/wailsapp/wails/v3/pkg/application"

// MacOptions are the macOS options of a tool window.
func MacOptions() application.MacWindow {
	return application.MacWindow{
		Backdrop:                     application.MacBackdropNormal,
		Appearance:                   application.NSAppearanceNameDarkAqua,
		DisableEscapeExitsFullscreen: true,
		// A plain window that floats over a full-screen main window. By default a new window of
		// an app in full screen gets a full-screen Space of its own.
		CollectionBehavior: application.MacWindowCollectionBehaviorManaged |
			application.MacWindowCollectionBehaviorFullScreenAuxiliary,
	}
}
