//go:build windows

package gpu

import (
	"fmt"
	"syscall"
)

func loadPlatformOpenCL() (*clAPI, error) {
	dll := syscall.NewLazyDLL("OpenCL.dll")
	if err := dll.Load(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOpenCLUnavailable, err)
	}

	proc := func(name string) (clCallFunc, error) {
		p := dll.NewProc(name)
		if err := p.Find(); err != nil {
			return nil, fmt.Errorf("%w: missing symbol %s: %w", ErrOpenCLUnavailable, name, err)
		}
		return func(args ...uintptr) uintptr {
			r1, _, _ := p.Call(args...)
			return r1
		}, nil
	}

	return bindCLAPI(proc)
}
