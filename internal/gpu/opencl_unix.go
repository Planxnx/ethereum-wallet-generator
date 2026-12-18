//go:build linux || darwin

package gpu

import (
	"fmt"
	"runtime"

	"github.com/ebitengine/purego"
)

func loadPlatformOpenCL() (*clAPI, error) {
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{"/System/Library/Frameworks/OpenCL.framework/OpenCL"}
	default:
		candidates = []string{"libOpenCL.so.1", "libOpenCL.so"}
	}

	var (
		handle  uintptr
		lastErr error
	)
	for _, lib := range candidates {
		h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err == nil {
			handle = h
			break
		}
		lastErr = err
	}
	if handle == 0 {
		return nil, fmt.Errorf("%w: %w", ErrOpenCLUnavailable, lastErr)
	}

	resolve := func(name string) (clCallFunc, error) {
		sym, err := purego.Dlsym(handle, name)
		if err != nil {
			return nil, fmt.Errorf("%w: missing symbol %s: %w", ErrOpenCLUnavailable, name, err)
		}
		return func(args ...uintptr) uintptr {
			r1, _, _ := purego.SyscallN(sym, args...)
			return r1
		}, nil
	}

	return bindCLAPI(resolve)
}
