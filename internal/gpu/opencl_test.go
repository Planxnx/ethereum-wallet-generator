package gpu

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenCLDeviceDiscovery(t *testing.T) {
	devices, err := ListDevices()
	if errors.Is(err, ErrOpenCLUnavailable) || errors.Is(err, ErrNoGPUDevice) {
		t.Skipf("skipping GPU hardware discovery test: %v", err)
	}
	require.NoError(t, err)
	require.NotEmpty(t, devices)

	for _, d := range devices {
		t.Logf("GPU #%d: %s (%s) | Platform: %s | Compute Units: %d | Global Mem: %d MiB | Max WorkGroup: %d | Version: %s",
			d.Index, d.Name, d.Vendor, d.PlatformName, d.MaxComputeUnits, d.GlobalMemBytes/(1024*1024), d.MaxWorkGroupSize, d.Version)
		assert.NotEmpty(t, d.Name)
		assert.Greater(t, d.MaxComputeUnits, uint32(0))
		assert.Greater(t, d.GlobalMemBytes, uint64(0))
	}
}
