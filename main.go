package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/planxnx/ethereum-wallet-generator/internal/generators"
	"github.com/planxnx/ethereum-wallet-generator/internal/gpu"
	"github.com/planxnx/ethereum-wallet-generator/internal/progressbar"
	"github.com/planxnx/ethereum-wallet-generator/internal/repository"
	"github.com/planxnx/ethereum-wallet-generator/utils"
	"github.com/planxnx/ethereum-wallet-generator/wallets"
)

type runner interface {
	Start() error
	Shutdown() error
}

func init() {
	if _, err := os.Stat("db"); os.IsNotExist(err) {
		if err := os.Mkdir("db", 0o750); err != nil {
			panic(err)
		}
	}
}

func main() {
	// Context with gracefully shutdown signal
	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGHUP,  // kill -SIGHUP XXXX
		syscall.SIGINT,  // kill -SIGINT XXXX or Ctrl+c
		syscall.SIGQUIT, // kill -SIGQUIT XXXX
		syscall.SIGTERM, // kill -SIGTERM XXXX
	)
	defer stop()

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
	useGPU := flag.Bool("gpu", false, "enable GPU acceleration using OpenCL")
	gpuDevice := flag.Int("gpu-device", 0, "set OpenCL GPU device index (use -gpu-list to inspect devices)")
	gpuList := flag.Bool("gpu-list", false, "list available OpenCL GPU devices and exit")
	gpuBatch := flag.Int("gpu-batch", 0, "override GPU work-items per dispatch (0 for auto)")
	flag.Parse()

	if *gpuList {
		printGPUDevices()
		return
	}

	// Wallet Address Validator
	contains := strings.Split(*contain, ",")
	*prefix = utils.Add0xPrefix(*prefix)
	validateAddress := buildAddressValidator(contains, *prefix, *suffix, *regEx, *strict)
	if *number <= 0 {
		*number = -1
	}
	if *limit <= 0 {
		*limit = *number
	}

	// Initialize GPU engine (when requested) before starting the progress bar so device info prints cleanly.
	var (
		gpuEngine *gpu.Engine
		gpuFilter *gpu.Filter
	)
	if *useGPU {
		gpuEngine, gpuFilter = initGPUEngine(*gpuDevice, *mode, *prefix, *suffix, contains, *strict, *regEx)
		if gpuEngine != nil {
			defer gpuEngine.Close()
		}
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

	var generator runner
	if gpuEngine != nil {
		generator = generators.NewGPU(
			repo,
			&generators.GPUConfig{
				Engine:           gpuEngine,
				Filter:           gpuFilter,
				AddressValidator: validateAddress,
				ProgressBar:      bar,
				Mode:             *mode,
				Bits:             *bits,
				BatchSize:        *gpuBatch,
				DryRun:           *isDryrun,
				Number:           *number,
				Limit:            *limit,
			},
		)
	} else {
		// Wallet generator (CPU)
		var walletGenerator wallets.Generator
		switch *mode {
		case 1:
			walletGenerator = wallets.NewGeneratorMnemonic(*bits)
		case 2:
			walletGenerator = wallets.NewGeneratorPrivatekey()
		default:
			panic("Invalid mode. See: https://github.com/Planxnx/ethereum-wallet-generator#Modes")
		}

		generator = generators.New(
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
	}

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

func printGPUDevices() {
	devices, err := gpu.ListDevices()
	if err != nil {
		log.Printf("GPU Error: %v", err)
		return
	}
	fmt.Println("Available OpenCL GPU devices:")
	for _, d := range devices {
		fmt.Printf("  [%d] %s (%s) | Platform: %s | Compute Units: %d | Memory: %d MiB | %s\n",
			d.Index, d.Name, d.Vendor, d.PlatformName, d.MaxComputeUnits, d.GlobalMemBytes/(1024*1024), d.Version)
	}
}

func buildAddressValidator(contains []string, prefix, suffix, regEx string, strict bool) func(string) bool {
	r, err := regexp.Compile(regEx)
	if err != nil {
		panic(err)
	}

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
		if prefix != "" && !strings.HasPrefix(address, prefix) {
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

func initGPUEngine(deviceIdx, mode int, prefix, suffix string, contains []string, strict bool, regEx string) (*gpu.Engine, *gpu.Filter) {
	filter, err := gpu.CompileFilter(prefix, suffix, contains, strict, regEx)
	if err != nil {
		log.Printf("GPU filter error (%v); falling back to CPU", err)
		return nil, nil
	}
	if filter.NeedsCPUFallback {
		log.Printf("GPU acceleration does not evaluate this regex or >%d contains patterns on-device; falling back to CPU", gpu.MaxContainsPatterns)
		return nil, nil
	}

	eng, err := gpu.NewEngine(deviceIdx)
	if err != nil {
		log.Printf("GPU initialization failed (%v); falling back to CPU", err)
		return nil, nil
	}
	if err := eng.PrepareMode(mode); err != nil {
		eng.Close()
		log.Printf("GPU kernel preparation failed (%v); falling back to CPU", err)
		return nil, nil
	}

	fmt.Printf("Using GPU [%d]: %s (%d CUs, %d MiB)\n",
		eng.Device().Index, eng.Device().Name, eng.Device().MaxComputeUnits, eng.Device().GlobalMemBytes/(1024*1024))
	return eng, filter
}
