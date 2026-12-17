//go:build (!darwin || !cgo) && !windows

package defaultapp

type otherPlatform struct{}

func newPlatform() platform { return otherPlatform{} }

func (otherPlatform) supported() bool             { return false }
func (otherPlatform) appBundle() string           { return "" }
func (otherPlatform) typeForExt(string) string    { return "" }
func (otherPlatform) defaultAppFor(string) string { return "" }
func (otherPlatform) setDefault(string) error     { return nil }
func (otherPlatform) viaSystemSettings() bool     { return false }
func (otherPlatform) register() error             { return nil }
func (otherPlatform) openSystemSettings() error   { return nil }
