package gpu

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/planxnx/ethereum-wallet-generator/bip39"
	"github.com/planxnx/ethereum-wallet-generator/wallets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestEngine(t *testing.T) *Engine {
	t.Helper()
	eng, err := NewEngine(0)
	if errors.Is(err, ErrOpenCLUnavailable) || errors.Is(err, ErrNoGPUDevice) {
		t.Skipf("skipping GPU test: %v", err)
	}
	require.NoError(t, err)
	t.Cleanup(func() { eng.Close() })
	return eng
}

func TestGPUMode2ExactVectorAndBatchAdvancement(t *testing.T) {
	eng := openTestEngine(t)

	// Target private key from standard Ethereum BIP-44 test vector:
	// address = 0x9858effd232b4033e47d90003d41ec34ecaeda94
	targetPrivHex := "1ab42cc412b618bdea3a599e3c9bae199ebf030895b039e9db1e30dafb12b727"
	targetAddr := "0x9858effd232b4033e47d90003d41ec34ecaeda94"

	targetKeyInt, ok := new(big.Int).SetString(targetPrivHex, 16)
	require.True(t, ok)

	// Seed thread 0 at targetKey - 300 so finding it proves BOTH:
	// 1) Initial windowed scalar multiplication P0 = k0 * G
	// 2) Stepping across a full 256-step Montgomery batch boundary (P += 256*G)
	// 3) Affine point addition + Keccak-256 + on-GPU prefix/suffix filter
	const offset = 300
	baseKeyInt := new(big.Int).Sub(targetKeyInt, big.NewInt(offset))
	baseKeys := make([][32]byte, 4)
	baseKeyInt.FillBytes(baseKeys[0][:])
	for i := 1; i < len(baseKeys); i++ {
		_, err := rand.Read(baseKeys[i][:])
		require.NoError(t, err)
	}

	filter, err := CompileFilter("0x9858effd", "eda94", nil, false, "")
	require.NoError(t, err)

	session, err := eng.NewMode2Session(baseKeys, filter, false)
	require.NoError(t, err)
	defer session.Close()

	// Rounds 0..3 cover steps [0..255]: must not match target (at offset 300) yet.
	for r := 0; r < 4; r++ {
		hits, runErr := session.RunRound(0, Mode2BatchSteps)
		require.NoError(t, runErr)
		assert.Empty(t, hits)
	}

	// Round 4 covers steps [256..319]: must find exact match at (thread=0, step=300).
	hits4, err := session.RunRound(0, Mode2BatchSteps)
	require.NoError(t, err)
	require.Len(t, hits4, 1)
	assert.Equal(t, uint32(0), hits4[0].WorkItem)
	assert.Equal(t, uint64(offset), hits4[0].StepOffset)

	wallet, err := ReconstructMode2Wallet(baseKeys[hits4[0].WorkItem], hits4[0].StepOffset)
	require.NoError(t, err)
	assert.Equal(t, targetAddr, wallet.Address)
	assert.Equal(t, targetPrivHex, wallet.PrivateKey)
}

func TestGPUMode2RandomBatchMatchesCPU(t *testing.T) {
	eng := openTestEngine(t)

	// Generate 1024 threads * 64 steps = 65,536 keys; filter prefix "0x00" (~256 expected matches).
	baseKeys, err := GenerateRandomBaseKeys(1024)
	require.NoError(t, err)

	filter, err := CompileFilter("0x00", "", []string{"0x00"}, false, "")
	require.NoError(t, err)

	session, err := eng.NewMode2Session(baseKeys, filter, false)
	require.NoError(t, err)
	defer session.Close()

	hits, err := session.RunRound(0, Mode2BatchSteps)
	require.NoError(t, err)
	require.NotEmpty(t, hits, "expected at least one 0x00 prefix hit across 65,536 keys")

	for _, hit := range hits {
		w, recErr := ReconstructMode2Wallet(baseKeys[hit.WorkItem], hit.StepOffset)
		require.NoError(t, recErr)
		assert.Equal(t, "0x00", w.Address[:4])

		// Independently verify private key -> address via go-ethereum.
		privKey, parseErr := crypto.HexToECDSA(w.PrivateKey)
		require.NoError(t, parseErr)
		wantAddr := "0x" + hex.EncodeToString(crypto.PubkeyToAddress(privKey.PublicKey).Bytes())
		assert.Equal(t, wantAddr, w.Address)
	}
}

func TestGPUMode1ExactVectors128And256Bits(t *testing.T) {
	eng := openTestEngine(t)

	t.Run("128-bit all-zero BIP-39 vector", func(t *testing.T) {
		entropies := make([]byte, 4*16)
		// Slot 2 has all-zero 128-bit entropy -> "abandon ... about" -> 0x9858effd232b4033e47d90003d41ec34ecaeda94
		for i := 0; i < 4; i++ {
			if i == 2 {
				continue
			}
			_, err := rand.Read(entropies[i*16 : (i+1)*16])
			require.NoError(t, err)
		}

		filter, err := CompileFilter("0x9858effd", "eda94", nil, false, "")
		require.NoError(t, err)

		hits, err := eng.SearchMode1Batch(entropies, 128, filter, false)
		require.NoError(t, err)
		require.Len(t, hits, 1)
		assert.Equal(t, uint32(2), hits[0])

		w, err := ReconstructMode1Wallet(entropies[hits[0]*16:(hits[0]+1)*16], 128)
		require.NoError(t, err)
		assert.Equal(t, "0x9858effd232b4033e47d90003d41ec34ecaeda94", w.Address)
		assert.Equal(t, "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about", w.Mnemonic)
	})

	t.Run("256-bit 24-word vector (>128 byte mnemonic exercises SHA-512 HMAC key hashing)", func(t *testing.T) {
		knownEntropy := []byte{
			6, 137, 161, 26, 237, 39, 33, 110, 228, 193, 105, 245, 181, 108, 133, 38,
			168, 102, 174, 148, 240, 219, 81, 74, 194, 162, 228, 218, 16, 148, 57, 156,
		}
		knownMnemonic, err := bip39.NewMnemonic(knownEntropy)
		require.NoError(t, err)
		require.Greater(t, len(knownMnemonic), 128, "24-word test mnemonic must exceed 128 bytes to test HMAC key pre-hashing")

		expectedWallet, err := ReconstructMode1Wallet(knownEntropy, 256)
		require.NoError(t, err)

		entropies := make([]byte, 4*32)
		for i := 0; i < 4; i++ {
			if i == 1 {
				copy(entropies[32:64], knownEntropy)
				continue
			}
			_, err := rand.Read(entropies[i*32 : (i+1)*32])
			require.NoError(t, err)
		}

		filter, err := CompileFilter(expectedWallet.Address[:10], expectedWallet.Address[36:], nil, false, "")
		require.NoError(t, err)

		hits, err := eng.SearchMode1Batch(entropies, 256, filter, false)
		require.NoError(t, err)
		require.Len(t, hits, 1)
		assert.Equal(t, uint32(1), hits[0])

		gotWallet, err := ReconstructMode1Wallet(entropies[hits[0]*32:(hits[0]+1)*32], 256)
		require.NoError(t, err)
		assert.Equal(t, expectedWallet.Address, gotWallet.Address)
		assert.Equal(t, expectedWallet.PrivateKey, gotWallet.PrivateKey)
		assert.Equal(t, knownMnemonic, gotWallet.Mnemonic)
		assert.Equal(t, wallets.DefaultBaseDerivationPathString, gotWallet.HDPath)
	})
}
