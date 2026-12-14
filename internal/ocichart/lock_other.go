//go:build !unix

package ocichart

func acquireFileLock(string) (func(), error) {
	return func() {}, nil
}
