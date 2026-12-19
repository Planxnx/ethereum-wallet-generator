package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/planxnx/ethereum-wallet-generator/internal/generators"
	"github.com/planxnx/ethereum-wallet-generator/internal/progressbar"
	"github.com/planxnx/ethereum-wallet-generator/internal/repository"
	"github.com/planxnx/ethereum-wallet-generator/utils"
	"github.com/planxnx/ethereum-wallet-generator/wallets"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func init() {
	if _, err := os.Stat("db"); os.IsNotExist(err) {
		if err := os.Mkdir("db", 0o750); err != nil {
			panic(err)
		}
	}
}

func main() {
	fmt.Println("===============ETH Wallet Generator===============")
	fmt.Println(" ")

	// Parse flags
	number := flag.Int("n", 10, "set number of generate times (not number of result wallets) (set number to -1 for Infinite loop ∞)")
	limit := flag.Int("limit", 0, "set limit number of result wallets. stop generate when result of vanity wallets reach the limit (set number to 0 for no limit)")
	dbPath := flag.String("db", "", "set sqlite output name eg. wallets.db (db file will create in /db)")
	concurrency := flag.Int("c", 1, "set concurrency value")
	bits := flag.Int("bit", 128, "set number of entropy bits [128, 256]")
	strict := flag.Bool("strict", false, "strict contains mode (required contains to use)")
	contain := flag.String("contains", "", "show only result that contained with the given letters (support for multiple characters)")
	prefix := flag.String("prefix", "", "show only result that prefix was matched with the given letters  (support for single character)")
	suffix := flag.String("suffix", "", "show only result that suffix was matched with the given letters (support for single character)")
	regEx := flag.String("regex", "", "show only result that was matched with given regex (eg. ^0x99 or ^0x00)")
	isDryrun := flag.Bool("dryrun", false, "generate wallet without a result (used for benchmark speed)")
	isCompatible := flag.Bool("compatible", false, "logging compatible mode (turn this on to fix logging glitch)")
	mode := flag.Int("mode", 1, "wallet generate mode [1: normal mode, 2: only private key mode(generate only privatekey, this fastest mode)]")
	var passphraseFlags stringSliceFlag
	flag.Var(&passphraseFlags, "passphrase", "BIP-39 passphrase(s) for wallet generation (comma-separated or repeat flag for multiple passphrases; mode 1 only)")
	passphraseFile := flag.String("passphrase-file", "", "path to file containing BIP-39 passphrases, one per line (mode 1 only)")
	flag.Parse()

	passphrases, hasCustomPassphrase, err := loadPassphrases(passphraseFlags, *passphraseFile)
	if err != nil {
		log.Fatalf("Passphrase Error: %v", err)
	}
	if err := validatePassphraseMode(*mode, hasCustomPassphrase); err != nil {
		log.Fatalf("Passphrase Error: %v", err)
	}

	// Context with gracefully shutdown signal
	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGHUP,  // kill -SIGHUP XXXX
		syscall.SIGINT,  // kill -SIGINT XXXX or Ctrl+c
		syscall.SIGQUIT, // kill -SIGQUIT XXXX
		syscall.SIGTERM, // kill -SIGTERM XXXX
	)
	defer stop()

	// Wallet Address Validator
	validateAddress := buildAddressValidator(*contain, *prefix, *suffix, *regEx, *strict)
	if *number <= 0 {
		*number = -1
	}
	if *limit <= 0 {
		*limit = *number
	}

	// Progress bar
	var bar progressbar.ProgressBar
	if *isCompatible {
		bar = progressbar.NewCompatibleProgressBar(*number)
	} else {
		bar = progressbar.NewStandardProgressBar(*number)
	}

	// Repository
	repo, closeRepo := openRepository(*dbPath, *isDryrun, *concurrency)
	defer closeRepo()

	// Wallet generator
	var walletGenerator wallets.Generator
	switch *mode {
	case 1:
		walletGenerator = wallets.NewGeneratorMnemonicWithPassphrases(*bits, passphrases...)
	case 2:
		walletGenerator = wallets.NewGeneratorPrivatekey()
	default:
		panic("Invalid mode. See: https://github.com/Planxnx/ethereum-wallet-generator#Modes")
	}

	generator := generators.New(
		walletGenerator,
		repo,
		generators.Config{
			AddresValidator: validateAddress,
			ProgressBar:     bar,
			DryRun:          *isDryrun,
			Concurrency:     *concurrency,
			Number:          *number,
			Limit:           *limit,
		},
	)

	go func() {
		<-ctx.Done()

		if err := generator.Shutdown(); err != nil {
			log.Printf("Generator Shutdown Error: %+v", err)
		}

		if err := repo.Close(); err != nil {
			log.Printf("WalletsRepo Close Error: %+v", err)
		}
	}()

	if err := generator.Start(); err != nil {
		log.Printf("Generator Error: %+v", err)
	}
}

func buildAddressValidator(contain, prefix, suffix, regEx string, strict bool) func(string) bool {
	r, err := regexp.Compile(regEx)
	if err != nil {
		panic(err)
	}
	contains := strings.Split(contain, ",")
	normalizedPrefix := utils.Add0xPrefix(prefix)

	return func(address string) bool {
		if len(contains) > 0 {
			cb := func(c string) bool {
				return strings.Contains(address, c)
			}
			if strict && !utils.Have(contains, cb) {
				return false
			}
			if !strict && !utils.Some(contains, cb) {
				return false
			}
		}
		if normalizedPrefix != "" && !strings.HasPrefix(address, normalizedPrefix) {
			return false
		}
		if suffix != "" && !strings.HasSuffix(address, suffix) {
			return false
		}
		if regEx != "" && !r.MatchString(address) {
			return false
		}
		return true
	}
}

func openRepository(dbPath string, isDryrun bool, concurrency int) (repo repository.Repository, cleanup func()) {
	if dbPath == "" {
		return repository.NewInMemoryRepository(), func() {}
	}

	db, err := gorm.Open(sqlite.Open("./db/"+dbPath), &gorm.Config{
		Logger:                 logger.Default.LogMode(logger.Silent),
		DryRun:                 isDryrun,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		panic(err)
	}

	if !isDryrun {
		if err := db.AutoMigrate(&wallets.Wallet{}); err != nil {
			panic(err)
		}
	}

	cleanup = func() {
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	}
	return repository.NewGormRepository(db, uint64(concurrency)), cleanup
}

func loadPassphrases(flagValues []string, filePath string) (passphrases []string, hasCustom bool, err error) {
	seen := make(map[string]struct{})
	result := make([]string, 0, len(flagValues))
	addUnique := func(p string) {
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		result = append(result, p)
	}

	for _, raw := range flagValues {
		if raw == "" {
			continue
		}
		for _, part := range strings.Split(raw, ",") {
			if part == "" {
				continue
			}
			addUnique(part)
		}
	}

	if filePath != "" {
		f, err := os.Open(filepath.Clean(filePath)) //nolint:gosec // user-specified CLI passphrase file path
		if err != nil {
			return nil, false, fmt.Errorf("failed to open passphrase file %q: %w", filePath, err)
		}
		defer func() { _ = f.Close() }()

		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSuffix(scanner.Text(), "\r")
			if line == "" {
				continue
			}
			addUnique(line)
		}
		if err := scanner.Err(); err != nil {
			return nil, false, fmt.Errorf("failed to read passphrase file %q: %w", filePath, err)
		}
	}

	if len(result) == 0 {
		return []string{""}, false, nil
	}
	return result, true, nil
}

func validatePassphraseMode(mode int, hasCustomPassphrase bool) error {
	if hasCustomPassphrase && mode != 1 {
		return errors.New("passphrase is only supported in mode 1 (mnemonic mode)")
	}
	return nil
}
