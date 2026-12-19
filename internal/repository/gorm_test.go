package repository

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/planxnx/ethereum-wallet-generator/wallets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestGormRepositoryPersistsPassphrase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "wallets.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger:                 logger.Default.LogMode(logger.Silent),
		SkipDefaultTransaction: true,
	})
	require.NoError(t, err)

	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer func() { _ = sqlDB.Close() }()

	require.NoError(t, db.AutoMigrate(&wallets.Wallet{}))

	repo := NewGormRepository(db, 1)
	input := &wallets.Wallet{
		Address:    "0x0002e20a2528c4fe90af8dd10a38231d1d937531",
		PrivateKey: "1ab42cc412b618bdea3a599e3c9bae199ebf030895b039e9db1e30dafb12b727",
		Mnemonic:   "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about",
		Passphrase: "myvanity-01",
		HDPath:     wallets.DefaultBaseDerivationPathString,
		Bits:       128,
	}

	require.NoError(t, repo.Insert(input))
	require.NoError(t, repo.Close())

	var stored wallets.Wallet
	require.NoError(t, db.First(&stored).Error)
	assert.Equal(t, input.Address, stored.Address)
	assert.Equal(t, input.Mnemonic, stored.Mnemonic)
	assert.Equal(t, "myvanity-01", stored.Passphrase)
}
