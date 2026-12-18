package generators

import (
	"crypto/rand"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/planxnx/ethereum-wallet-generator/internal/gpu"
	"github.com/planxnx/ethereum-wallet-generator/internal/progressbar"
	"github.com/planxnx/ethereum-wallet-generator/internal/repository"
	"github.com/planxnx/ethereum-wallet-generator/wallets"
)

// GPUConfig configures GPU-accelerated wallet generation.
type GPUConfig struct {
	Engine           *gpu.Engine
	Filter           gpu.Filter
	AddressValidator func(address string) bool
	ProgressBar      progressbar.ProgressBar
	Mode             int
	Bits             int
	BatchSize        int
	DryRun           bool
	Number           int
	Limit            int
}

// GPUGenerator runs Mode 1 (mnemonic) or Mode 2 (private key) wallet generation on an OpenCL GPU.
type GPUGenerator struct {
	repo   repository.Repository
	config GPUConfig

	isShutdown atomic.Bool
	stopFlag   atomic.Bool
	shutDownWg sync.WaitGroup
}

// NewGPU constructs a GPU-accelerated wallet generator.
func NewGPU(repo repository.Repository, cfg GPUConfig) *GPUGenerator {
	return &GPUGenerator{
		repo:   repo,
		config: cfg,
	}
}

// Start runs GPU wallet generation until Number attempts, Limit matches, or Shutdown is called.
func (g *GPUGenerator) Start() error {
	g.isShutdown.Store(false)
	g.stopFlag.Store(false)
	g.shutDownWg.Add(1)
	defer g.shutDownWg.Done()

	var (
		bar           = g.config.ProgressBar
		resolvedCount int64
		totalTried    int64
		start         = time.Now()
	)

	defer func() {
		_ = bar.Finish()

		if err := g.repo.Close(); err != nil {
			log.Printf("[ERROR] failed to close repository: %+v\n", err)
		}

		if w := g.repo.Result(); len(w) > 0 && !g.config.DryRun {
			col2Name := "Seed"
			var result strings.Builder
			for _, wallet := range w {
				col2 := wallet.Mnemonic
				if wallet.Mnemonic == "" {
					col2 = wallet.PrivateKey
					col2Name = "Private Key"
				}
				if _, err := fmt.Fprintf(&result, "%-42s %s\n", wallet.Address, col2); err != nil {
					continue
				}
			}
			fmt.Printf("\n%-42s %s\n", "Address", col2Name)
			fmt.Printf("%-42s %s\n", strings.Repeat("-", 42), strings.Repeat("-", 90))
			fmt.Println(result.String())
		}

		elapsed := time.Since(start)
		secs := elapsed.Seconds()
		if secs <= 0 {
			secs = 1e-9
		}
		fmt.Printf("\nGPU Device: %s\n", g.config.Engine.Device().Name)
		fmt.Printf("Generation Speed: %.2f w/s\n", float64(totalTried)/secs)
		fmt.Printf("Resolved Speed: %.2f w/s\n", float64(resolvedCount)/secs)
		fmt.Printf("Total Duration: %v\n", elapsed)
		fmt.Printf("Total Wallet Resolved: %d w\n", resolvedCount)
		fmt.Printf("\nCopyright (C) 2023 Planxnx <planxthanee@gmail.com>\n")

		g.isShutdown.Store(true)
	}()

	switch g.config.Mode {
	case 1:
		return g.runMode1(&totalTried, &resolvedCount)
	case 2:
		return g.runMode2(&totalTried, &resolvedCount)
	default:
		return fmt.Errorf("unsupported GPU mode %d", g.config.Mode)
	}
}

// Shutdown signals the GPU generator loop to exit cleanly after the current batch.
func (g *GPUGenerator) Shutdown() error {
	if g.isShutdown.Load() {
		return nil
	}
	g.stopFlag.Store(true)
	g.shutDownWg.Wait()
	return nil
}

func (g *GPUGenerator) isUnfiltered() bool {
	return len(g.config.Filter.PrefixNibbles) == 0 &&
		len(g.config.Filter.SuffixNibbles) == 0 &&
		len(g.config.Filter.Contains) == 0
}

func (g *GPUGenerator) limitReached(resolved int64) bool {
	return g.config.Limit >= 0 && resolved >= int64(g.config.Limit)
}

func (g *GPUGenerator) handleCandidate(w *wallets.Wallet, resolvedCount *int64) bool {
	if g.limitReached(*resolvedCount) {
		return false
	}
	if g.config.AddressValidator != nil && !g.config.AddressValidator(w.Address) {
		return true
	}
	if err := g.repo.Insert(w); err != nil {
		log.Printf("[ERROR] failed to insert wallet to db: %+v\n", err)
		return true
	}
	*resolvedCount++
	return !g.limitReached(*resolvedCount)
}

func (g *GPUGenerator) runMode2(totalTried, resolvedCount *int64) error {
	workItems := g.config.BatchSize
	if workItems <= 0 {
		workItems = g.config.Engine.RecommendedMode2WorkItems()
	}
	if g.config.Number > 0 && g.config.Number < workItems {
		workItems = g.config.Number
	}

	unfilteredSave := g.isUnfiltered() && !g.config.DryRun
	if unfilteredSave && workItems > gpu.DefaultMaxHitsPerBatch {
		workItems = gpu.DefaultMaxHitsPerBatch
	}

	baseKeys, err := gpu.GenerateRandomBaseKeys(workItems)
	if err != nil {
		return fmt.Errorf("failed to seed GPU base keys: %w", err)
	}

	sess, err := g.config.Engine.NewMode2Session(baseKeys, g.config.Filter, g.config.DryRun)
	if err != nil {
		return fmt.Errorf("failed to initialize GPU mode 2 session: %w", err)
	}
	defer sess.Close()

	for !g.stopFlag.Load() && !g.limitReached(*resolvedCount) {
		if g.config.Number >= 0 && *totalTried >= int64(g.config.Number) {
			break
		}

		activeItems := workItems
		steps := gpu.Mode2BatchSteps

		if unfilteredSave {
			// Ensure every unfiltered wallet fits inside the GPU hit buffer without drops.
			maxBatch := gpu.DefaultMaxHitsPerBatch
			if g.config.Limit > 0 {
				remLimit := g.config.Limit - int(*resolvedCount)
				if remLimit < maxBatch {
					maxBatch = remLimit
				}
			}
			if activeItems*steps > maxBatch {
				if maxBatch < activeItems {
					activeItems = maxBatch
					steps = 1
				} else {
					steps = maxBatch / activeItems
				}
			}
		}

		if g.config.Number > 0 {
			remaining := int64(g.config.Number) - *totalTried
			if remaining <= 0 {
				break
			}
			if remaining < int64(activeItems) {
				activeItems = int(remaining)
				steps = 1
			} else if remaining < int64(activeItems*steps) {
				steps = int(remaining / int64(activeItems))
			}
		}

		if activeItems <= 0 || steps <= 0 {
			break
		}

		hits, runErr := sess.RunRound(uint32(activeItems), uint32(steps))
		if runErr != nil {
			return fmt.Errorf("GPU mode 2 batch failed: %w", runErr)
		}

		tried := int64(activeItems * steps)
		*totalTried += tried
		if g.config.DryRun && g.isUnfiltered() {
			*resolvedCount += tried
		}

		for _, hit := range hits {
			if int(hit.WorkItem) >= len(baseKeys) {
				continue
			}
			w, recErr := gpu.ReconstructMode2Wallet(baseKeys[hit.WorkItem], hit.StepOffset)
			if recErr != nil {
				log.Printf("[ERROR] failed to reconstruct GPU wallet: %+v\n", recErr)
				continue
			}
			if !g.handleCandidate(w, resolvedCount) {
				break
			}
		}

		_ = g.config.ProgressBar.SetResolved(int(*resolvedCount))
		_ = g.config.ProgressBar.Add(int(tried))
	}

	return nil
}

func (g *GPUGenerator) runMode1(totalTried, resolvedCount *int64) error {
	bits := g.config.Bits
	if bits == 0 {
		bits = wallets.DefaultMnemonicBits
	}
	entBytes := bits / 8

	batchSize := g.config.BatchSize
	if batchSize <= 0 {
		batchSize = g.config.Engine.RecommendedMode1BatchSize()
	}

	unfilteredSave := g.isUnfiltered() && !g.config.DryRun
	if unfilteredSave && batchSize > gpu.DefaultMaxHitsPerBatch {
		batchSize = gpu.DefaultMaxHitsPerBatch
	}

	entropies := make([]byte, batchSize*entBytes)

	for !g.stopFlag.Load() && !g.limitReached(*resolvedCount) {
		count := batchSize
		if g.config.Number > 0 {
			remaining := int64(g.config.Number) - *totalTried
			if remaining <= 0 {
				break
			}
			if remaining < int64(count) {
				count = int(remaining)
			}
		}
		if unfilteredSave && g.config.Limit > 0 {
			remLimit := g.config.Limit - int(*resolvedCount)
			if remLimit < count {
				count = remLimit
			}
		}
		if count <= 0 {
			break
		}

		slice := entropies[:count*entBytes]
		if _, err := rand.Read(slice); err != nil {
			return fmt.Errorf("failed to generate mnemonic entropy batch: %w", err)
		}

		hits, err := g.config.Engine.SearchMode1Batch(slice, bits, g.config.Filter, g.config.DryRun)
		if err != nil {
			return fmt.Errorf("GPU mode 1 batch failed: %w", err)
		}

		tried := int64(count)
		*totalTried += tried
		if g.config.DryRun && g.isUnfiltered() {
			*resolvedCount += tried
		}

		for _, idx := range hits {
			off := int(idx) * entBytes
			if off+entBytes > len(slice) {
				continue
			}
			w, recErr := gpu.ReconstructMode1Wallet(slice[off:off+entBytes], bits)
			if recErr != nil {
				log.Printf("[ERROR] failed to reconstruct GPU mnemonic wallet: %+v\n", recErr)
				continue
			}
			if !g.handleCandidate(w, resolvedCount) {
				break
			}
		}

		_ = g.config.ProgressBar.SetResolved(int(*resolvedCount))
		_ = g.config.ProgressBar.Add(count)
	}

	return nil
}
