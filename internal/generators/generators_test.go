package generators

import (
	"strings"
	"testing"

	"github.com/planxnx/ethereum-wallet-generator/internal/repository"
	"github.com/planxnx/ethereum-wallet-generator/wallets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type noopProgressBar struct{}

func (noopProgressBar) Increment() error       { return nil }
func (noopProgressBar) SetResolved(int) error  { return nil }
func (noopProgressBar) Finish() error          { return nil }

func TestFormatWalletsTable(t *testing.T) {
	t.Run("mnemonic wallets without passphrase keep 2-column layout", func(t *testing.T) {
		out := formatWalletsTable([]*wallets.Wallet{
			{
				Address:  "0x9858effd232b4033e47d90003d41ec34ecaeda94",
				Mnemonic: "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about",
			},
		})

		assert.Contains(t, out, "Address")
		assert.Contains(t, out, "Seed")
		assert.NotContains(t, out, "Passphrase")
		assert.Contains(t, out, "0x9858effd232b4033e47d90003d41ec34ecaeda94")
		assert.Contains(t, out, "abandon abandon abandon")
	})

	t.Run("private key wallets keep Private Key header", func(t *testing.T) {
		out := formatWalletsTable([]*wallets.Wallet{
			{
				Address:    "0x9858effd232b4033e47d90003d41ec34ecaeda94",
				PrivateKey: "1ab42cc412b618bdea3a599e3c9bae199ebf030895b039e9db1e30dafb12b727",
			},
		})

		assert.Contains(t, out, "Private Key")
		assert.NotContains(t, out, "Passphrase")
		assert.Contains(t, out, "1ab42cc412b618bdea3a599e3c9bae199ebf030895b039e9db1e30dafb12b727")
	})

	t.Run("wallets with passphrase display Address, Passphrase, and Seed columns", func(t *testing.T) {
		out := formatWalletsTable([]*wallets.Wallet{
			{
				Address:    "0x0002e20a2528c4fe90af8dd10a38231d1d937531",
				Mnemonic:   "jump skull butter topic bronze member feed wait flee oven deer rabbit",
				Passphrase: "myvanity-01",
			},
			{
				Address:    "0x000ff528ae048f2cb71cea8cdeb0198ad45ff09f",
				Mnemonic:   "rotate change tooth design price milk derive olympic small sudden payment hover",
				Passphrase: "a-much-longer-passphrase-02",
			},
		})

		lines := strings.Split(strings.TrimSpace(out), "\n")
		require.GreaterOrEqual(t, len(lines), 4)
		assert.Contains(t, lines[0], "Address")
		assert.Contains(t, lines[0], "Passphrase")
		assert.Contains(t, lines[0], "Seed")
		assert.Contains(t, out, "0x0002e20a2528c4fe90af8dd10a38231d1d937531")
		assert.Contains(t, out, "myvanity-01")
		assert.Contains(t, out, "jump skull butter topic")
		assert.Contains(t, out, "a-much-longer-passphrase-02")
	})
}

func TestGeneratorPreservesPassphrases(t *testing.T) {
	repo := repository.NewInMemoryRepository()
	gen := New(
		wallets.NewGeneratorMnemonicWithPassphrases(128, "p1", "p2"),
		repo,
		Config{
			ProgressBar: noopProgressBar{},
			Concurrency: 2,
			Number:      6,
			Limit:       6,
		},
	)

	err := gen.Start()
	require.NoError(t, err)

	results := repo.Result()
	require.Len(t, results, 6)

	seen := map[string]int{}
	for _, w := range results {
		seen[w.Passphrase]++
		verified, verifyErr := wallets.NewWalletFromMnemonic(w.Mnemonic, w.Passphrase, w.Bits)
		require.NoError(t, verifyErr)
		assert.Equal(t, w.Address, verified.Address)
	}
	assert.Equal(t, 3, seen["p1"])
	assert.Equal(t, 3, seen["p2"])
}
