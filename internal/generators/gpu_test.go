package generators

import (
	"errors"
	"strings"
	"testing"

	"github.com/planxnx/ethereum-wallet-generator/internal/gpu"
	"github.com/planxnx/ethereum-wallet-generator/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type trackingProgressBar struct {
	added    int
	resolved int
	finished bool
}

func (b *trackingProgressBar) Increment() error {
	b.added++
	return nil
}

func (b *trackingProgressBar) Add(n int) error {
	b.added += n
	return nil
}

func (b *trackingProgressBar) SetResolved(r int) error {
	b.resolved = r
	return nil
}

func (b *trackingProgressBar) Finish() error {
	b.finished = true
	return nil
}

func TestGPUGeneratorMode2AndMode1(t *testing.T) {
	eng, err := gpu.NewEngine(0)
	if errors.Is(err, gpu.ErrOpenCLUnavailable) || errors.Is(err, gpu.ErrNoGPUDevice) {
		t.Skipf("skipping GPU generator test: %v", err)
	}
	require.NoError(t, err)
	defer eng.Close()

	t.Run("mode 2 finds exact limit of vanity addresses and validates on CPU", func(t *testing.T) {
		repo := repository.NewInMemoryRepository()
		bar := &trackingProgressBar{}
		filter, fErr := gpu.CompileFilter("0x00", "", nil, false, "")
		require.NoError(t, fErr)

		gen := NewGPU(repo, &GPUConfig{
			Engine: eng,
			Filter: filter,
			AddressValidator: func(addr string) bool {
				return strings.HasPrefix(addr, "0x00")
			},
			ProgressBar: bar,
			Mode:        2,
			BatchSize:   256,
			Number:      -1,
			Limit:       3,
		})

		require.NoError(t, gen.Start())
		results := repo.Result()
		require.Len(t, results, 3)
		assert.True(t, bar.finished)
		assert.Equal(t, 3, bar.resolved)
		assert.Greater(t, bar.added, 0)

		for _, w := range results {
			assert.True(t, strings.HasPrefix(w.Address, "0x00"), "address %s did not match prefix", w.Address)
			assert.NotEmpty(t, w.PrivateKey)
			assert.Empty(t, w.Mnemonic)
		}
	})

	t.Run("mode 2 respects exact finite attempt count -n", func(t *testing.T) {
		repo := repository.NewInMemoryRepository()
		bar := &trackingProgressBar{}
		filter, fErr := gpu.CompileFilter("0x", "", nil, false, "")
		require.NoError(t, fErr)

		gen := NewGPU(repo, &GPUConfig{
			Engine:      eng,
			Filter:      filter,
			ProgressBar: bar,
			Mode:        2,
			BatchSize:   128,
			Number:      50,
			Limit:       50,
		})

		require.NoError(t, gen.Start())
		assert.Equal(t, 50, bar.added)
		assert.Len(t, repo.Result(), 50)
	})

	t.Run("mode 1 finds vanity mnemonic wallets verified on CPU", func(t *testing.T) {
		repo := repository.NewInMemoryRepository()
		bar := &trackingProgressBar{}
		filter, fErr := gpu.CompileFilter("0x0", "", nil, false, "")
		require.NoError(t, fErr)

		gen := NewGPU(repo, &GPUConfig{
			Engine: eng,
			Filter: filter,
			AddressValidator: func(addr string) bool {
				return strings.HasPrefix(addr, "0x0")
			},
			ProgressBar: bar,
			Mode:        1,
			Bits:        128,
			BatchSize:   256,
			Number:      -1,
			Limit:       2,
		})

		require.NoError(t, gen.Start())
		results := repo.Result()
		require.Len(t, results, 2)
		assert.True(t, bar.finished)

		for _, w := range results {
			assert.True(t, strings.HasPrefix(w.Address, "0x0"))
			assert.NotEmpty(t, w.Mnemonic)
			assert.Equal(t, 128, w.Bits)
		}
	})
}
