// Package gpu implements cross-platform, zero-CGO OpenCL GPU acceleration for Ethereum vanity wallet generation.
package gpu

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"
)

// DeviceInfo describes an available OpenCL GPU device.
type DeviceInfo struct {
	Index            int
	PlatformName     string
	Name             string
	Vendor           string
	Version          string
	MaxComputeUnits  uint32
	MaxWorkGroupSize uint64
	GlobalMemBytes   uint64

	platformID uintptr
	deviceID   uintptr
}

type clCallFunc func(args ...uintptr) uintptr

type clArg struct {
	isUint32 bool
	memVal   uintptr
	u32Val   uint32
}

type clAPI struct {
	getPlatformIDs          clCallFunc
	getPlatformInfo         clCallFunc
	getDeviceIDs            clCallFunc
	getDeviceInfo           clCallFunc
	createContext           clCallFunc
	releaseContext          clCallFunc
	createCommandQueue      clCallFunc
	releaseCommandQueue     clCallFunc
	createBuffer            clCallFunc
	releaseMemObject        clCallFunc
	createProgramWithSource clCallFunc
	buildProgram            clCallFunc
	getProgramBuildInfo     clCallFunc
	releaseProgram          clCallFunc
	createKernel            clCallFunc
	releaseKernel           clCallFunc
	setKernelArg            clCallFunc
	enqueueWriteBuffer      clCallFunc
	enqueueReadBuffer       clCallFunc
	enqueueNDRangeKernel    clCallFunc
	finish                  clCallFunc
}

const (
	clSuccess             = 0
	clDeviceNotFound      = -1
	clPlatformNotFoundKHR = -1001

	clPlatformName = 0x0902

	clDeviceTypeGPU = 1 << 2

	clDeviceMaxComputeUnits  = 0x1002
	clDeviceMaxWorkGroupSize = 0x1004
	clDeviceGlobalMemSize    = 0x101F
	clDeviceName             = 0x102B
	clDeviceVendor           = 0x102C
	clDeviceVersion          = 0x102F

	clMemReadWrite   = 1 << 0
	clMemWriteOnly   = 1 << 1
	clMemReadOnly    = 1 << 2
	clMemCopyHostPtr = 1 << 5

	clProgramBuildLog = 0x1183

	clFalse = 0
	clTrue  = 1
)

var (
	// ErrOpenCLUnavailable indicates that no OpenCL runtime library could be loaded on this system.
	ErrOpenCLUnavailable = errors.New("OpenCL runtime not available on this system")
	// ErrNoGPUDevice indicates that OpenCL is present, but no GPU devices were found.
	ErrNoGPUDevice = errors.New("no OpenCL GPU devices found")

	openCLOnce sync.Once
	openCLAPI  *clAPI
	openCLErr  error

	clErrorNames = map[int32]string{
		0:     "CL_SUCCESS",
		-1:    "CL_DEVICE_NOT_FOUND (-1)",
		-2:    "CL_DEVICE_NOT_AVAILABLE (-2)",
		-4:    "CL_MEM_OBJECT_ALLOCATION_FAILURE (-4)",
		-5:    "CL_OUT_OF_RESOURCES (-5)",
		-6:    "CL_OUT_OF_HOST_MEMORY (-6)",
		-11:   "CL_BUILD_PROGRAM_FAILURE (-11)",
		-30:   "CL_INVALID_VALUE (-30)",
		-33:   "CL_INVALID_DEVICE (-33)",
		-38:   "CL_INVALID_MEM_OBJECT (-38)",
		-45:   "CL_INVALID_PROGRAM_EXECUTABLE (-45)",
		-46:   "CL_INVALID_KERNEL_NAME (-46)",
		-49:   "CL_INVALID_ARG_INDEX (-49)",
		-50:   "CL_INVALID_ARG_VALUE (-50)",
		-51:   "CL_INVALID_ARG_SIZE (-51)",
		-52:   "CL_INVALID_KERNEL_ARGS (-52)",
		-54:   "CL_INVALID_WORK_GROUP_SIZE (-54)",
		-1001: "CL_PLATFORM_NOT_FOUND_KHR (-1001)",
	}
)

func loadOpenCL() (*clAPI, error) {
	openCLOnce.Do(func() {
		openCLAPI, openCLErr = loadPlatformOpenCL()
	})
	return openCLAPI, openCLErr
}

func bindCLAPI(resolve func(string) (clCallFunc, error)) (*clAPI, error) {
	api := &clAPI{}
	bindings := []struct {
		name string
		dst  *clCallFunc
	}{
		{"clGetPlatformIDs", &api.getPlatformIDs},
		{"clGetPlatformInfo", &api.getPlatformInfo},
		{"clGetDeviceIDs", &api.getDeviceIDs},
		{"clGetDeviceInfo", &api.getDeviceInfo},
		{"clCreateContext", &api.createContext},
		{"clReleaseContext", &api.releaseContext},
		{"clCreateCommandQueue", &api.createCommandQueue},
		{"clReleaseCommandQueue", &api.releaseCommandQueue},
		{"clCreateBuffer", &api.createBuffer},
		{"clReleaseMemObject", &api.releaseMemObject},
		{"clCreateProgramWithSource", &api.createProgramWithSource},
		{"clBuildProgram", &api.buildProgram},
		{"clGetProgramBuildInfo", &api.getProgramBuildInfo},
		{"clReleaseProgram", &api.releaseProgram},
		{"clCreateKernel", &api.createKernel},
		{"clReleaseKernel", &api.releaseKernel},
		{"clSetKernelArg", &api.setKernelArg},
		{"clEnqueueWriteBuffer", &api.enqueueWriteBuffer},
		{"clEnqueueReadBuffer", &api.enqueueReadBuffer},
		{"clEnqueueNDRangeKernel", &api.enqueueNDRangeKernel},
		{"clFinish", &api.finish},
	}

	for _, b := range bindings {
		fn, err := resolve(b.name)
		if err != nil {
			return nil, err
		}
		*b.dst = fn
	}
	return api, nil
}

// ListDevices enumerates all OpenCL GPU devices available on the host.
func ListDevices() ([]DeviceInfo, error) {
	api, err := loadOpenCL()
	if err != nil {
		return nil, err
	}

	var numPlatforms uint32
	rc := int32(api.getPlatformIDs(0, 0, uintptr(unsafe.Pointer(&numPlatforms)))) //nolint:gosec // OpenCL C FFI
	if rc == clPlatformNotFoundKHR || numPlatforms == 0 {
		return nil, ErrNoGPUDevice
	}
	if rc != clSuccess {
		return nil, fmt.Errorf("clGetPlatformIDs count failed: %s", clErrMsg(rc))
	}

	platforms := make([]uintptr, numPlatforms)
	rc = int32(api.getPlatformIDs(uintptr(numPlatforms), uintptr(unsafe.Pointer(&platforms[0])), 0)) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(platforms)
	if rc != clSuccess {
		return nil, fmt.Errorf("clGetPlatformIDs list failed: %s", clErrMsg(rc))
	}

	devices := make([]DeviceInfo, 0, len(platforms))
	for _, plat := range platforms {
		platName := api.platformInfoString(plat, clPlatformName)

		var numDevices uint32
		rc = int32(api.getDeviceIDs(plat, clDeviceTypeGPU, 0, 0, uintptr(unsafe.Pointer(&numDevices)))) //nolint:gosec // OpenCL C FFI
		if rc == clDeviceNotFound || numDevices == 0 {
			continue
		}
		if rc != clSuccess {
			continue
		}

		devIDs := make([]uintptr, numDevices)
		rc = int32(api.getDeviceIDs(plat, clDeviceTypeGPU, uintptr(numDevices), uintptr(unsafe.Pointer(&devIDs[0])), 0)) //nolint:gosec // OpenCL C FFI
		runtime.KeepAlive(devIDs)
		if rc != clSuccess {
			continue
		}

		for _, devID := range devIDs {
			info := DeviceInfo{
				Index:            len(devices),
				PlatformName:     platName,
				Name:             api.deviceInfoString(devID, clDeviceName),
				Vendor:           api.deviceInfoString(devID, clDeviceVendor),
				Version:          api.deviceInfoString(devID, clDeviceVersion),
				MaxComputeUnits:  api.deviceInfoUint32(devID, clDeviceMaxComputeUnits),
				MaxWorkGroupSize: api.deviceInfoSizeT(devID, clDeviceMaxWorkGroupSize),
				GlobalMemBytes:   api.deviceInfoUint64(devID, clDeviceGlobalMemSize),
				platformID:       plat,
				deviceID:         devID,
			}
			devices = append(devices, info)
		}
	}

	if len(devices) == 0 {
		return nil, ErrNoGPUDevice
	}
	return devices, nil
}

func (api *clAPI) platformInfoString(plat uintptr, param uint32) string {
	var size uintptr
	rc := int32(api.getPlatformInfo(plat, uintptr(param), 0, 0, uintptr(unsafe.Pointer(&size)))) //nolint:gosec // OpenCL C FFI
	if rc != clSuccess || size == 0 {
		return ""
	}
	buf := make([]byte, size)
	rc = int32(api.getPlatformInfo(plat, uintptr(param), size, uintptr(unsafe.Pointer(&buf[0])), 0)) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(buf)
	if rc != clSuccess {
		return ""
	}
	return strings.TrimSpace(string(bytes.TrimRight(buf, "\x00")))
}

func (api *clAPI) deviceInfoString(dev uintptr, param uint32) string {
	var size uintptr
	rc := int32(api.getDeviceInfo(dev, uintptr(param), 0, 0, uintptr(unsafe.Pointer(&size)))) //nolint:gosec // OpenCL C FFI
	if rc != clSuccess || size == 0 {
		return ""
	}
	buf := make([]byte, size)
	rc = int32(api.getDeviceInfo(dev, uintptr(param), size, uintptr(unsafe.Pointer(&buf[0])), 0)) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(buf)
	if rc != clSuccess {
		return ""
	}
	return strings.TrimSpace(string(bytes.TrimRight(buf, "\x00")))
}

func (api *clAPI) deviceInfoUint32(dev uintptr, param uint32) uint32 {
	var val uint32
	_ = api.getDeviceInfo(dev, uintptr(param), unsafe.Sizeof(val), uintptr(unsafe.Pointer(&val)), 0) //nolint:gosec // OpenCL C FFI
	return val
}

func (api *clAPI) deviceInfoUint64(dev uintptr, param uint32) uint64 {
	var val uint64
	_ = api.getDeviceInfo(dev, uintptr(param), unsafe.Sizeof(val), uintptr(unsafe.Pointer(&val)), 0) //nolint:gosec // OpenCL C FFI
	return val
}

func (api *clAPI) deviceInfoSizeT(dev uintptr, param uint32) uint64 {
	var val uintptr
	_ = api.getDeviceInfo(dev, uintptr(param), unsafe.Sizeof(val), uintptr(unsafe.Pointer(&val)), 0) //nolint:gosec // OpenCL C FFI
	return uint64(val)
}

func (api *clAPI) createBufferBytes(ctx uintptr, flags uint64, size int, hostData []byte) (uintptr, error) {
	var hostPtr uintptr
	if len(hostData) > 0 {
		hostPtr = uintptr(unsafe.Pointer(&hostData[0])) //nolint:gosec // OpenCL C FFI
	}
	var errCode int32
	mem := api.createBuffer(ctx, uintptr(flags), uintptr(size), hostPtr, uintptr(unsafe.Pointer(&errCode))) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(hostData)
	if errCode != clSuccess || mem == 0 {
		return 0, fmt.Errorf("clCreateBuffer(%d bytes) failed: %s", size, clErrMsg(errCode))
	}
	return mem, nil
}

func (api *clAPI) writeBufferBytes(queue, mem uintptr, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	rc := int32(api.enqueueWriteBuffer(
		queue, mem, clTrue, 0, uintptr(len(data)),
		uintptr(unsafe.Pointer(&data[0])), //nolint:gosec // OpenCL C FFI
		0, 0, 0,
	))
	runtime.KeepAlive(data)
	if rc != clSuccess {
		return fmt.Errorf("clEnqueueWriteBuffer(%d bytes) failed: %s", len(data), clErrMsg(rc))
	}
	return nil
}

func (api *clAPI) readBufferBytes(queue, mem uintptr, dst []byte) error {
	if len(dst) == 0 {
		return nil
	}
	rc := int32(api.enqueueReadBuffer(
		queue, mem, clTrue, 0, uintptr(len(dst)),
		uintptr(unsafe.Pointer(&dst[0])), //nolint:gosec // OpenCL C FFI
		0, 0, 0,
	))
	runtime.KeepAlive(dst)
	if rc != clSuccess {
		return fmt.Errorf("clEnqueueReadBuffer(%d bytes) failed: %s", len(dst), clErrMsg(rc))
	}
	return nil
}

func (api *clAPI) buildKernelProgram(ctx, dev uintptr, source string) (uintptr, error) {
	srcBytes := []byte(source)
	srcPtr := &srcBytes[0]
	srcLen := uintptr(len(srcBytes))
	var errCode int32

	prog := api.createProgramWithSource(
		ctx, 1,
		uintptr(unsafe.Pointer(&srcPtr)),  //nolint:gosec // OpenCL C FFI
		uintptr(unsafe.Pointer(&srcLen)),  //nolint:gosec // OpenCL C FFI
		uintptr(unsafe.Pointer(&errCode)), //nolint:gosec // OpenCL C FFI
	)
	runtime.KeepAlive(srcBytes)
	runtime.KeepAlive(srcPtr)
	if errCode != clSuccess || prog == 0 {
		return 0, fmt.Errorf("clCreateProgramWithSource failed: %s", clErrMsg(errCode))
	}

	rc := int32(api.buildProgram(prog, 1, uintptr(unsafe.Pointer(&dev)), 0, 0, 0)) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(&dev)
	if rc != clSuccess {
		buildLog := api.programBuildLog(prog, dev)
		_ = api.releaseProgram(prog)
		return 0, fmt.Errorf("clBuildProgram failed (%s):\n%s", clErrMsg(rc), buildLog)
	}
	return prog, nil
}

func (api *clAPI) programBuildLog(prog, dev uintptr) string {
	var size uintptr
	rc := int32(api.getProgramBuildInfo(prog, dev, clProgramBuildLog, 0, 0, uintptr(unsafe.Pointer(&size)))) //nolint:gosec // OpenCL C FFI
	if rc != clSuccess || size == 0 {
		return "(no build log available)"
	}
	buf := make([]byte, size)
	rc = int32(api.getProgramBuildInfo(prog, dev, clProgramBuildLog, size, uintptr(unsafe.Pointer(&buf[0])), 0)) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(buf)
	if rc != clSuccess {
		return "(failed to read build log)"
	}
	return strings.TrimSpace(string(bytes.TrimRight(buf, "\x00")))
}

func (api *clAPI) createKernelByName(prog uintptr, name string) (uintptr, error) {
	cName := append([]byte(name), 0)
	var errCode int32
	k := api.createKernel(prog, uintptr(unsafe.Pointer(&cName[0])), uintptr(unsafe.Pointer(&errCode))) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(cName)
	if errCode != clSuccess || k == 0 {
		return 0, fmt.Errorf("clCreateKernel(%q) failed: %s", name, clErrMsg(errCode))
	}
	return k, nil
}

func (api *clAPI) setKernelArgMem(kernel uintptr, idx uint32, mem uintptr) error {
	rc := int32(api.setKernelArg(kernel, uintptr(idx), unsafe.Sizeof(mem), uintptr(unsafe.Pointer(&mem)))) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(&mem)
	if rc != clSuccess {
		return fmt.Errorf("clSetKernelArg(mem, %d) failed: %s", idx, clErrMsg(rc))
	}
	return nil
}

func (api *clAPI) setKernelArgUint32(kernel uintptr, idx, val uint32) error {
	rc := int32(api.setKernelArg(kernel, uintptr(idx), unsafe.Sizeof(val), uintptr(unsafe.Pointer(&val)))) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(&val)
	if rc != clSuccess {
		return fmt.Errorf("clSetKernelArg(uint32, %d) failed: %s", idx, clErrMsg(rc))
	}
	return nil
}

func clMemArg(mem uintptr) clArg {
	return clArg{memVal: mem}
}

func clU32Arg(val uint32) clArg {
	return clArg{isUint32: true, u32Val: val}
}

func (api *clAPI) setKernelArgs(kernel uintptr, args ...clArg) error {
	for i, arg := range args {
		idx := uint32(i)
		if arg.isUint32 {
			if err := api.setKernelArgUint32(kernel, idx, arg.u32Val); err != nil {
				return err
			}
			continue
		}
		if err := api.setKernelArgMem(kernel, idx, arg.memVal); err != nil {
			return err
		}
	}
	return nil
}

func (api *clAPI) enqueue1D(queue, kernel, globalSize uintptr) error {
	rc := int32(api.enqueueNDRangeKernel(
		queue, kernel, 1, 0,
		uintptr(unsafe.Pointer(&globalSize)), //nolint:gosec // OpenCL C FFI
		0, 0, 0, 0,
	))
	runtime.KeepAlive(&globalSize)
	if rc != clSuccess {
		return fmt.Errorf("clEnqueueNDRangeKernel(%d) failed: %s", globalSize, clErrMsg(rc))
	}
	return nil
}

func clErrMsg(code int32) string {
	if msg, ok := clErrorNames[code]; ok {
		return msg
	}
	return fmt.Sprintf("CL_ERROR(%d)", code)
}
