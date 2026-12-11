//go:build !darwin

package diag

// physFootprint is only measured on macOS; elsewhere RSS from ps is used.
func physFootprint(int) int64 { return -1 }

// physFootprintPeak is only measured on macOS.
func physFootprintPeak(int) int64 { return -1 }

// helperProcesses returns nothing outside macOS: WebKitGTK and WebView2 helpers are
// ordinary child processes, so the parent/child walk already finds them.
func helperProcesses(int) []int { return nil }
