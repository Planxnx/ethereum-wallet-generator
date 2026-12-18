//go:build !windows && !linux && !darwin

package gpu

func loadPlatformOpenCL() (*clAPI, error) {
	return nil, ErrOpenCLUnavailable
}
