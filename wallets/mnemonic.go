package wallets

import (
	"crypto/ecdsa"
	"sync/atomic"

	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/ethereum/go-ethereum/accounts"
	"github.com/pkg/errors"
	"github.com/planxnx/ethereum-wallet-generator/bip39"
)

var (
	// DefaultBaseDerivationPath is the base path from which custom derivation endpoints
	// are incremented. As such, the first account will be at m/44'/60'/0'/0/0, the second
	// at m/44'/60'/0'/0/1, etc.
	DefaultBaseDerivationPath       = accounts.DefaultBaseDerivationPath
	DefaultBaseDerivationPathString = DefaultBaseDerivationPath.String()
)

// NewGeneratorMnemonic returns a new wallet generator that uses a mnemonic (BIP39) and a derivation path (BIP44) to generate a wallet.
func NewGeneratorMnemonic(bitSize int) Generator {
	return NewGeneratorMnemonicWithPassphrases(bitSize, "")
}

// NewGeneratorMnemonicWithPassphrases returns a new wallet generator that derives wallets
// from freshly generated BIP-39 mnemonics combined with the provided passphrase(s).
// When multiple passphrases are provided, attempts cycle across them evenly in a concurrency-safe manner.
func NewGeneratorMnemonicWithPassphrases(bitSize int, passphrases ...string) Generator {
	list := make([]string, len(passphrases))
	copy(list, passphrases)
	if len(list) == 0 {
		list = []string{""}
	}

	var counter atomic.Uint64
	return func() (*Wallet, error) {
		mnemonic, err := NewMnemonic(bitSize)
		if err != nil {
			return nil, err
		}

		passphrase := list[0]
		if len(list) > 1 {
			idx := (counter.Add(1) - 1) % uint64(len(list))
			passphrase = list[idx]
		}

		return NewWalletFromMnemonic(mnemonic, passphrase, bitSize)
	}
}

// NewWalletFromMnemonic derives an Ethereum wallet from the given BIP-39 mnemonic and optional passphrase.
func NewWalletFromMnemonic(mnemonic, passphrase string, bitSize int) (*Wallet, error) {
	privateKey, err := deriveWallet(bip39.NewSeed(mnemonic, passphrase), DefaultBaseDerivationPath)
	if err != nil {
		return nil, err
	}

	wallet, err := NewFromPrivatekey(privateKey)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	wallet.Bits = bitSize
	wallet.Mnemonic = mnemonic
	wallet.Passphrase = passphrase
	wallet.HDPath = DefaultBaseDerivationPathString

	return wallet, nil
}

// NewMnemonic returns a new mnemonic(BIP39) with the given bit size.
func NewMnemonic(bitSize int) (string, error) {
	entropy, err := bip39.NewEntropy(bitSize)
	if err != nil {
		return "", errors.WithStack(err)
	}

	mnemonic, err := bip39.NewMnemonic(entropy)
	if err != nil {
		return "", errors.WithStack(err)
	}

	return mnemonic, nil
}

func deriveWallet(seed []byte, path accounts.DerivationPath) (*ecdsa.PrivateKey, error) {
	key, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	for _, n := range path {
		key, err = key.Derive(n)
		if err != nil {
			return nil, errors.WithStack(err)
		}
	}

	privateKey, err := key.ECPrivKey()
	privateKeyECDSA := privateKey.ToECDSA()
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return privateKeyECDSA, nil
}
