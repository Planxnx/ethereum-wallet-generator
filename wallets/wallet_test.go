package wallets

import (
	"crypto/rand"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestByteToString(t *testing.T) {
	{
		expectedBytes := []byte("hello world")
		expected := string(expectedBytes)
		actual := b2s(expectedBytes)
		if expected != actual {
			t.Errorf("expected: %s, actual: %s", expected, actual)
		}
	}
	{
		expectedBytes := make([]byte, 1024*1024)
		if _, err := rand.Read(expectedBytes); err != nil {
			t.Error(err)
			t.FailNow()
		}

		expected := string(expectedBytes)
		actual := b2s(expectedBytes)
		if expected != actual {
			t.Errorf("expected: %s, actual: %s", expected, actual)
		}
	}
	{
		expectedBytes := make([]byte, 1024*1024)
		expected := string(expectedBytes)
		actual := b2s(expectedBytes)
		if expected != actual {
			t.Errorf("expected: %s, actual: %s", expected, actual)
		}
	}
}

func TestNewWalletFromMnemonicWithPassphrase(t *testing.T) {
	const mnemonic = "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"

	t.Run("empty passphrase matches standard BIP-44 Ethereum vector", func(t *testing.T) {
		wallet, err := NewWalletFromMnemonic(mnemonic, "", 128)
		require.NoError(t, err)
		assert.Equal(t, "0x9858effd232b4033e47d90003d41ec34ecaeda94", wallet.Address)
		assert.Equal(t, "1ab42cc412b618bdea3a599e3c9bae199ebf030895b039e9db1e30dafb12b727", wallet.PrivateKey)
		assert.Equal(t, mnemonic, wallet.Mnemonic)
		assert.Equal(t, "", wallet.Passphrase)
		assert.Equal(t, 128, wallet.Bits)
		assert.Equal(t, DefaultBaseDerivationPathString, wallet.HDPath)
	})

	t.Run("non-empty passphrase derives distinct deterministic wallet", func(t *testing.T) {
		walletWithPass, err := NewWalletFromMnemonic(mnemonic, "TREZOR", 128)
		require.NoError(t, err)
		assert.Equal(t, "0x9c32f71d4db8fb9e1a58b0a80df79935e7256fa6", walletWithPass.Address)
		assert.Equal(t, "62f1d86b246c81bdd8f6c166d56896a4a5e1eddbcaebe06480e5c0bc74c28224", walletWithPass.PrivateKey)
		assert.Equal(t, "TREZOR", walletWithPass.Passphrase)
		assert.Equal(t, mnemonic, walletWithPass.Mnemonic)

		walletWithoutPass, err := NewWalletFromMnemonic(mnemonic, "", 128)
		require.NoError(t, err)
		assert.NotEqual(t, walletWithoutPass.Address, walletWithPass.Address)
		assert.NotEqual(t, walletWithoutPass.PrivateKey, walletWithPass.PrivateKey)
	})
}

func TestNewGeneratorMnemonicWithPassphrases(t *testing.T) {
	t.Run("single passphrase", func(t *testing.T) {
		gen := NewGeneratorMnemonicWithPassphrases(128, "myvanity-01")
		wallet, err := gen()
		require.NoError(t, err)
		assert.Equal(t, "myvanity-01", wallet.Passphrase)
		assert.NotEmpty(t, wallet.Mnemonic)

		// Re-deriving with the same passphrase reproduces the exact same address.
		verified, err := NewWalletFromMnemonic(wallet.Mnemonic, "myvanity-01", 128)
		require.NoError(t, err)
		assert.Equal(t, wallet.Address, verified.Address)
		assert.Equal(t, wallet.PrivateKey, verified.PrivateKey)

		// Re-deriving without the passphrase yields a completely different address.
		withoutPass, err := NewWalletFromMnemonic(wallet.Mnemonic, "", 128)
		require.NoError(t, err)
		assert.NotEqual(t, wallet.Address, withoutPass.Address)
	})

	t.Run("multiple passphrases cycle evenly and safely under concurrency", func(t *testing.T) {
		passphrases := []string{"pass-alpha", "pass-beta", "pass-gamma"}
		gen := NewGeneratorMnemonicWithPassphrases(128, passphrases...)

		const total = 12
		results := make([]*Wallet, total)
		var wg sync.WaitGroup
		for i := 0; i < total; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				w, err := gen()
				require.NoError(t, err)
				results[idx] = w
			}(i)
		}
		wg.Wait()

		counts := make(map[string]int, len(passphrases))
		for _, w := range results {
			counts[w.Passphrase]++
			verified, err := NewWalletFromMnemonic(w.Mnemonic, w.Passphrase, 128)
			require.NoError(t, err)
			assert.Equal(t, w.Address, verified.Address)
		}
		for _, p := range passphrases {
			assert.Equal(t, total/len(passphrases), counts[p], "expected even distribution for passphrase %q", p)
		}
	})

	t.Run("empty passphrase slice defaults to empty string", func(t *testing.T) {
		gen := NewGeneratorMnemonicWithPassphrases(128)
		wallet, err := gen()
		require.NoError(t, err)
		assert.Equal(t, "", wallet.Passphrase)
	})
}
