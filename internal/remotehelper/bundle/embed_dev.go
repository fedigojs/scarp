//go:build !bundle_helpers

package bundle

func loadEmbedded(_ string, _ string) (*Binary, bool, error) {
	return nil, false, nil
}
