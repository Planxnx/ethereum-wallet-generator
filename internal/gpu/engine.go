package gpu

import (
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"runtime"
	"sync"
	"unsafe"

	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/planxnx/ethereum-wallet-generator/bip39"
	"github.com/planxnx/ethereum-wallet-generator/wallets"
)

// Mode2Hit represents a matching private key candidate returned by the GPU.
type Mode2Hit struct {
	WorkItem   uint32
	StepOffset uint64
}

// Engine manages an OpenCL GPU context, compiled kernels, and shared lookup tables.
type Engine struct {
	api    *clAPI
	device DeviceInfo

	ctx   uintptr
	queue uintptr

	progMode2      uintptr
	kInitPrivKey   uintptr
	kSearchPrivKey uintptr

	progMode1   uintptr
	kSearchMnem uintptr

	bufGTable    uintptr
	bufWordChars uintptr
	bufWordLens  uintptr

	// Reusable Mode 1 batch buffers
	m1EntropyBuf  uintptr
	m1EntropyCap  int
	m1FilterBuf   uintptr
	m1HitsBuf     uintptr
	m1HitCountBuf uintptr
	m1MaxHits     uint32

	closed bool
}

// Mode2Session holds persistent GPU state for incremental Mode 2 (private key) vanity searches.
type Mode2Session struct {
	eng         *Engine
	numItems    uint32
	maxHits     uint32
	dryRun      uint32
	roundOffset uint64

	bufPoints   uintptr
	bufFilter   uintptr
	bufHits     uintptr
	bufHitCount uintptr

	closed bool
}

const (
	// Mode2BatchSteps is the number of sequential EC point additions per Mode 2 work-item per round.
	Mode2BatchSteps = 64
	// DefaultMaxHitsPerBatch caps the GPU hit buffer to avoid overflowing device memory when no filter is set.
	DefaultMaxHitsPerBatch = 16384
)

var (
	//go:embed kernels/secp256k1.cl
	clSecp256k1Source string
	//go:embed kernels/keccak256.cl
	clKeccak256Source string
	//go:embed kernels/sha2.cl
	clSHA2Source string
	//go:embed kernels/vanity_match.cl
	clVanityMatchSource string
	//go:embed kernels/mode2_kernel.cl
	clMode2Source string
	//go:embed kernels/mode1_kernel.cl
	clMode1Source string

	gTableOnce  sync.Once
	gTableBytes []byte

	wordlistOnce  sync.Once
	wordCharsData []byte
	wordLensData  []byte

	secp256k1N = crypto.S256().Params().N
)

// NewEngine initializes OpenCL on the selected GPU device index and compiles the vanity search kernels.
func NewEngine(deviceIdx int) (*Engine, error) {
	devices, err := ListDevices()
	if err != nil {
		return nil, err
	}
	if deviceIdx < 0 || deviceIdx >= len(devices) {
		return nil, fmt.Errorf("invalid GPU device index %d (found %d device(s))", deviceIdx, len(devices))
	}

	api, err := loadOpenCL()
	if err != nil {
		return nil, err
	}

	dev := devices[deviceIdx]
	eng := &Engine{
		api:       api,
		device:    dev,
		m1MaxHits: DefaultMaxHitsPerBatch,
	}

	devID := dev.deviceID
	var errCode int32
	eng.ctx = api.createContext(0, 1, uintptr(unsafe.Pointer(&devID)), 0, 0, uintptr(unsafe.Pointer(&errCode))) //nolint:gosec // OpenCL C FFI
	runtime.KeepAlive(&devID)
	if errCode != clSuccess || eng.ctx == 0 {
		return nil, fmt.Errorf("clCreateContext failed: %s", clErrMsg(errCode))
	}

	eng.queue = api.createCommandQueue(eng.ctx, devID, 0, uintptr(unsafe.Pointer(&errCode))) //nolint:gosec // OpenCL C FFI
	if errCode != clSuccess || eng.queue == 0 {
		eng.Close()
		return nil, fmt.Errorf("clCreateCommandQueue failed: %s", clErrMsg(errCode))
	}

	gTable := precomputedGTable()
	eng.bufGTable, err = api.createBufferBytes(eng.ctx, clMemReadOnly|clMemCopyHostPtr, len(gTable), gTable)
	if err != nil {
		eng.Close()
		return nil, err
	}

	return eng, nil
}

func (e *Engine) ensureMode2Program() error {
	if e.progMode2 != 0 {
		return nil
	}
	src := clSecp256k1Source + "\n" +
		clKeccak256Source + "\n" +
		clVanityMatchSource + "\n" +
		clMode2Source + "\n"

	var err error
	e.progMode2, err = e.api.buildKernelProgram(e.ctx, e.device.deviceID, src)
	if err != nil {
		return err
	}
	e.kInitPrivKey, err = e.api.createKernelByName(e.progMode2, "init_privkey_points")
	if err != nil {
		return err
	}
	e.kSearchPrivKey, err = e.api.createKernelByName(e.progMode2, "search_privkey_batch")
	if err != nil {
		return err
	}
	return nil
}

func (e *Engine) ensureMode1Program() error {
	if e.progMode1 != 0 {
		return nil
	}
	src := clSecp256k1Source + "\n" +
		clKeccak256Source + "\n" +
		clSHA2Source + "\n" +
		clVanityMatchSource + "\n" +
		clMode1Source + "\n"

	var err error
	e.progMode1, err = e.api.buildKernelProgram(e.ctx, e.device.deviceID, src)
	if err != nil {
		return err
	}
	e.kSearchMnem, err = e.api.createKernelByName(e.progMode1, "search_mnemonic_batch")
	if err != nil {
		return err
	}

	wChars, wLens := precomputedWordlist()
	e.bufWordChars, err = e.api.createBufferBytes(e.ctx, clMemReadOnly|clMemCopyHostPtr, len(wChars), wChars)
	if err != nil {
		return err
	}
	e.bufWordLens, err = e.api.createBufferBytes(e.ctx, clMemReadOnly|clMemCopyHostPtr, len(wLens), wLens)
	if err != nil {
		return err
	}
	e.m1FilterBuf, err = e.api.createBufferBytes(e.ctx, clMemReadOnly, FilterBufferSize, nil)
	if err != nil {
		return err
	}
	e.m1HitsBuf, err = e.api.createBufferBytes(e.ctx, clMemWriteOnly, int(e.m1MaxHits)*4, nil)
	if err != nil {
		return err
	}
	e.m1HitCountBuf, err = e.api.createBufferBytes(e.ctx, clMemReadWrite, 4, nil)
	if err != nil {
		return err
	}
	return nil
}

// Device returns metadata for the active OpenCL GPU device.
func (e *Engine) Device() DeviceInfo {
	return e.device
}

// PrepareMode precompiles the OpenCL program for the given generation mode (1 or 2)
// so first-run JIT compilation completes before progress reporting and timing begin.
func (e *Engine) PrepareMode(mode int) error {
	switch mode {
	case 1:
		return e.ensureMode1Program()
	case 2:
		return e.ensureMode2Program()
	default:
		return fmt.Errorf("unsupported GPU mode %d", mode)
	}
}

// RecommendedMode2WorkItems returns a balanced work-item count based on the GPU's compute units.
// Each work-item evaluates Mode2BatchSteps (256) keys per dispatch.
func (e *Engine) RecommendedMode2WorkItems() int {
	cu := int(e.device.MaxComputeUnits)
	if cu <= 0 {
		return 16384
	}
	// ~1024 work-items per CU gives high occupancy while keeping each dispatch ~30-80ms for responsive UI/Ctrl+C.
	items := cu * 1024
	if items < 4096 {
		items = 4096
	}
	if items > 131072 {
		items = 131072
	}
	return items
}

// RecommendedMode1BatchSize returns a balanced mnemonic batch size per dispatch based on GPU compute units.
func (e *Engine) RecommendedMode1BatchSize() int {
	cu := int(e.device.MaxComputeUnits)
	if cu <= 0 {
		return 4096
	}
	items := cu * 256
	if items < 1024 {
		items = 1024
	}
	if items > 32768 {
		items = 32768
	}
	return items
}

// Close releases all OpenCL buffers, kernels, program, queue, and context.
func (e *Engine) Close() {
	if e.closed {
		return
	}
	e.closed = true

	releaseMem := func(m *uintptr) {
		if *m != 0 {
			_ = e.api.releaseMemObject(*m)
			*m = 0
		}
	}
	releaseMem(&e.m1EntropyBuf)
	releaseMem(&e.m1FilterBuf)
	releaseMem(&e.m1HitsBuf)
	releaseMem(&e.m1HitCountBuf)
	releaseMem(&e.bufWordLens)
	releaseMem(&e.bufWordChars)
	releaseMem(&e.bufGTable)

	if e.kSearchMnem != 0 {
		_ = e.api.releaseKernel(e.kSearchMnem)
		e.kSearchMnem = 0
	}
	if e.kSearchPrivKey != 0 {
		_ = e.api.releaseKernel(e.kSearchPrivKey)
		e.kSearchPrivKey = 0
	}
	if e.kInitPrivKey != 0 {
		_ = e.api.releaseKernel(e.kInitPrivKey)
		e.kInitPrivKey = 0
	}
	if e.progMode1 != 0 {
		_ = e.api.releaseProgram(e.progMode1)
		e.progMode1 = 0
	}
	if e.progMode2 != 0 {
		_ = e.api.releaseProgram(e.progMode2)
		e.progMode2 = 0
	}
	if e.queue != 0 {
		_ = e.api.releaseCommandQueue(e.queue)
		e.queue = 0
	}
	if e.ctx != 0 {
		_ = e.api.releaseContext(e.ctx)
		e.ctx = 0
	}
}

// NewMode2Session initializes GPU points P_0 = k_0 * G for each CSPRNG base private key.
func (e *Engine) NewMode2Session(baseKeys [][32]byte, filter Filter, dryRun bool) (*Mode2Session, error) {
	if len(baseKeys) == 0 {
		return nil, errors.New("baseKeys must not be empty")
	}
	if err := e.ensureMode2Program(); err != nil {
		return nil, err
	}

	numItems := uint32(len(baseKeys))
	rawKeys := make([]byte, len(baseKeys)*32)
	for i := range baseKeys {
		copy(rawKeys[i*32:(i+1)*32], baseKeys[i][:])
	}

	bufKeys, err := e.api.createBufferBytes(e.ctx, clMemReadOnly|clMemCopyHostPtr, len(rawKeys), rawKeys)
	if err != nil {
		return nil, err
	}
	defer func() { _ = e.api.releaseMemObject(bufKeys) }()

	sess := &Mode2Session{
		eng:      e,
		numItems: numItems,
		maxHits:  DefaultMaxHitsPerBatch,
	}
	if dryRun {
		sess.dryRun = 1
	}

	sess.bufPoints, err = e.api.createBufferBytes(e.ctx, clMemReadWrite, len(baseKeys)*64, nil)
	if err != nil {
		return nil, err
	}

	packedFilter := filter.Pack()
	sess.bufFilter, err = e.api.createBufferBytes(e.ctx, clMemReadOnly|clMemCopyHostPtr, len(packedFilter), packedFilter)
	if err != nil {
		sess.Close()
		return nil, err
	}

	sess.bufHits, err = e.api.createBufferBytes(e.ctx, clMemWriteOnly, int(sess.maxHits)*8, nil)
	if err != nil {
		sess.Close()
		return nil, err
	}

	sess.bufHitCount, err = e.api.createBufferBytes(e.ctx, clMemReadWrite, 4, nil)
	if err != nil {
		sess.Close()
		return nil, err
	}

	// Compute initial P_0 = k_0 * G on GPU.
	if err := e.api.setKernelArgMem(e.kInitPrivKey, 0, bufKeys); err != nil {
		sess.Close()
		return nil, err
	}
	if err := e.api.setKernelArgMem(e.kInitPrivKey, 1, e.bufGTable); err != nil {
		sess.Close()
		return nil, err
	}
	if err := e.api.setKernelArgMem(e.kInitPrivKey, 2, sess.bufPoints); err != nil {
		sess.Close()
		return nil, err
	}
	if err := e.api.setKernelArgUint32(e.kInitPrivKey, 3, numItems); err != nil {
		sess.Close()
		return nil, err
	}
	if err := e.api.enqueue1D(e.queue, e.kInitPrivKey, uintptr(numItems)); err != nil {
		sess.Close()
		return nil, err
	}
	if rc := int32(e.api.finish(e.queue)); rc != clSuccess {
		sess.Close()
		return nil, fmt.Errorf("clFinish(init_privkey_points) failed: %s", clErrMsg(rc))
	}

	return sess, nil
}

// RunRound evaluates up to stepsCount (1..Mode2BatchSteps) sequential private keys for activeItems work-items
// (0 means all work-items) and advances those points by Mode2BatchSteps*G.
func (s *Mode2Session) RunRound(activeItems, stepsCount uint32) ([]Mode2Hit, error) {
	if s.closed {
		return nil, errors.New("mode2 session is closed")
	}
	if activeItems == 0 || activeItems > s.numItems {
		activeItems = s.numItems
	}
	if stepsCount == 0 || stepsCount > Mode2BatchSteps {
		return nil, fmt.Errorf("stepsCount must be in [1, %d], got %d", Mode2BatchSteps, stepsCount)
	}

	api := s.eng.api
	zero := make([]byte, 4)
	if err := api.writeBufferBytes(s.eng.queue, s.bufHitCount, zero); err != nil {
		return nil, err
	}

	k := s.eng.kSearchPrivKey
	if err := api.setKernelArgMem(k, 0, s.bufPoints); err != nil {
		return nil, err
	}
	if err := api.setKernelArgMem(k, 1, s.eng.bufGTable); err != nil {
		return nil, err
	}
	if err := api.setKernelArgMem(k, 2, s.bufFilter); err != nil {
		return nil, err
	}
	if err := api.setKernelArgMem(k, 3, s.bufHits); err != nil {
		return nil, err
	}
	if err := api.setKernelArgMem(k, 4, s.bufHitCount); err != nil {
		return nil, err
	}
	if err := api.setKernelArgUint32(k, 5, s.maxHits); err != nil {
		return nil, err
	}
	if err := api.setKernelArgUint32(k, 6, activeItems); err != nil {
		return nil, err
	}
	if err := api.setKernelArgUint32(k, 7, stepsCount); err != nil {
		return nil, err
	}
	if err := api.setKernelArgUint32(k, 8, s.dryRun); err != nil {
		return nil, err
	}

	if err := api.enqueue1D(s.eng.queue, k, uintptr(activeItems)); err != nil {
		return nil, err
	}
	if rc := int32(api.finish(s.eng.queue)); rc != clSuccess {
		return nil, fmt.Errorf("clFinish(search_privkey_batch) failed: %s", clErrMsg(rc))
	}

	baseOffset := s.roundOffset
	s.roundOffset += Mode2BatchSteps

	if s.dryRun != 0 {
		return nil, nil
	}

	countBuf := make([]byte, 4)
	if err := api.readBufferBytes(s.eng.queue, s.bufHitCount, countBuf); err != nil {
		return nil, err
	}
	hitCount := binary.LittleEndian.Uint32(countBuf)
	if hitCount == 0 {
		return nil, nil
	}
	if hitCount > s.maxHits {
		hitCount = s.maxHits
	}

	rawHits := make([]byte, int(hitCount)*8)
	if err := api.readBufferBytes(s.eng.queue, s.bufHits, rawHits); err != nil {
		return nil, err
	}

	hits := make([]Mode2Hit, hitCount)
	for i := uint32(0); i < hitCount; i++ {
		hits[i] = Mode2Hit{
			WorkItem:   binary.LittleEndian.Uint32(rawHits[i*8 : i*8+4]),
			StepOffset: baseOffset + uint64(binary.LittleEndian.Uint32(rawHits[i*8+4:i*8+8])),
		}
	}
	return hits, nil
}

// Close frees GPU memory buffers associated with this Mode 2 session.
func (s *Mode2Session) Close() {
	if s.closed {
		return
	}
	s.closed = true
	api := s.eng.api
	if s.bufHitCount != 0 {
		_ = api.releaseMemObject(s.bufHitCount)
		s.bufHitCount = 0
	}
	if s.bufHits != 0 {
		_ = api.releaseMemObject(s.bufHits)
		s.bufHits = 0
	}
	if s.bufFilter != 0 {
		_ = api.releaseMemObject(s.bufFilter)
		s.bufFilter = 0
	}
	if s.bufPoints != 0 {
		_ = api.releaseMemObject(s.bufPoints)
		s.bufPoints = 0
	}
}

// SearchMode1Batch runs BIP-39 + BIP-44 (m/44'/60'/0'/0/0) derivation and vanity filtering on GPU.
// entropies must contain numItems * (bitSize/8) bytes where bitSize is 128 or 256.
func (e *Engine) SearchMode1Batch(entropies []byte, bitSize int, filter Filter, dryRun bool) ([]uint32, error) {
	if err := e.ensureMode1Program(); err != nil {
		return nil, err
	}
	if bitSize != 128 && bitSize != 256 {
		return nil, fmt.Errorf("GPU mode 1 supports 128 or 256 entropy bits, got %d", bitSize)
	}
	entBytes := bitSize / 8
	if len(entropies) == 0 || len(entropies)%entBytes != 0 {
		return nil, fmt.Errorf("entropies length %d must be a positive multiple of %d", len(entropies), entBytes)
	}
	numItems := uint32(len(entropies) / entBytes)

	if len(entropies) > e.m1EntropyCap {
		if e.m1EntropyBuf != 0 {
			_ = e.api.releaseMemObject(e.m1EntropyBuf)
			e.m1EntropyBuf = 0
		}
		var err error
		e.m1EntropyBuf, err = e.api.createBufferBytes(e.ctx, clMemReadOnly, len(entropies), nil)
		if err != nil {
			return nil, err
		}
		e.m1EntropyCap = len(entropies)
	}

	if err := e.api.writeBufferBytes(e.queue, e.m1EntropyBuf, entropies); err != nil {
		return nil, err
	}
	if err := e.api.writeBufferBytes(e.queue, e.m1FilterBuf, filter.Pack()); err != nil {
		return nil, err
	}
	if err := e.api.writeBufferBytes(e.queue, e.m1HitCountBuf, make([]byte, 4)); err != nil {
		return nil, err
	}

	var dryFlag uint32
	if dryRun {
		dryFlag = 1
	}

	k := e.kSearchMnem
	if err := e.api.setKernelArgMem(k, 0, e.m1EntropyBuf); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgMem(k, 1, e.bufWordChars); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgMem(k, 2, e.bufWordLens); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgMem(k, 3, e.bufGTable); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgMem(k, 4, e.m1FilterBuf); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgMem(k, 5, e.m1HitsBuf); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgMem(k, 6, e.m1HitCountBuf); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgUint32(k, 7, e.m1MaxHits); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgUint32(k, 8, numItems); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgUint32(k, 9, uint32(entBytes)); err != nil {
		return nil, err
	}
	if err := e.api.setKernelArgUint32(k, 10, dryFlag); err != nil {
		return nil, err
	}

	if err := e.api.enqueue1D(e.queue, k, uintptr(numItems)); err != nil {
		return nil, err
	}
	if rc := int32(e.api.finish(e.queue)); rc != clSuccess {
		return nil, fmt.Errorf("clFinish(search_mnemonic_batch) failed: %s", clErrMsg(rc))
	}

	if dryRun {
		return nil, nil
	}

	countBuf := make([]byte, 4)
	if err := e.api.readBufferBytes(e.queue, e.m1HitCountBuf, countBuf); err != nil {
		return nil, err
	}
	hitCount := binary.LittleEndian.Uint32(countBuf)
	if hitCount == 0 {
		return nil, nil
	}
	if hitCount > e.m1MaxHits {
		hitCount = e.m1MaxHits
	}

	rawHits := make([]byte, int(hitCount)*4)
	if err := e.api.readBufferBytes(e.queue, e.m1HitsBuf, rawHits); err != nil {
		return nil, err
	}

	hits := make([]uint32, hitCount)
	for i := uint32(0); i < hitCount; i++ {
		hits[i] = binary.LittleEndian.Uint32(rawHits[i*4 : i*4+4])
	}
	return hits, nil
}

// GenerateRandomBaseKeys creates count independent 256-bit CSPRNG private keys in [1, n-1].
func GenerateRandomBaseKeys(count int) ([][32]byte, error) {
	keys := make([][32]byte, count)
	one := big.NewInt(1)
	maxVal := new(big.Int).Sub(secp256k1N, one)

	for i := 0; i < count; i++ {
		for {
			if _, err := rand.Read(keys[i][:]); err != nil {
				return nil, fmt.Errorf("failed to read CSPRNG base key: %w", err)
			}
			k := new(big.Int).SetBytes(keys[i][:])
			if k.Cmp(one) >= 0 && k.Cmp(maxVal) < 0 {
				break
			}
		}
	}
	return keys, nil
}

// ReconstructMode2Wallet computes (baseKey + stepOffset) mod n on CPU and derives the verified Ethereum wallet.
func ReconstructMode2Wallet(baseKey [32]byte, stepOffset uint64) (*wallets.Wallet, error) {
	k := new(big.Int).SetBytes(baseKey[:])
	k.Add(k, new(big.Int).SetUint64(stepOffset))
	k.Mod(k, secp256k1N)
	if k.Sign() == 0 {
		return nil, errors.New("derived scalar is zero")
	}

	var keyBytes [32]byte
	k.FillBytes(keyBytes[:])

	privKey, err := crypto.ToECDSA(keyBytes[:])
	if err != nil {
		return nil, fmt.Errorf("failed to reconstruct ECDSA private key: %w", err)
	}
	w, err := wallets.NewFromPrivatekey(privKey)
	if err != nil {
		return nil, fmt.Errorf("failed to build wallet from private key: %w", err)
	}
	return w, nil
}

// ReconstructMode1Wallet re-derives a BIP-39 + BIP-44 Ethereum wallet on CPU from raw entropy bytes.
func ReconstructMode1Wallet(entropy []byte, bitSize int) (*wallets.Wallet, error) {
	mnemonic, err := bip39.NewMnemonic(entropy)
	if err != nil {
		return nil, fmt.Errorf("failed to build mnemonic: %w", err)
	}

	seed := bip39.NewSeed(mnemonic, "")
	key, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		return nil, fmt.Errorf("failed to derive master key: %w", err)
	}
	for _, n := range wallets.DefaultBaseDerivationPath {
		key, err = key.Derive(n)
		if err != nil {
			return nil, fmt.Errorf("failed to derive BIP-44 path: %w", err)
		}
	}

	ecPriv, err := key.ECPrivKey()
	if err != nil {
		return nil, fmt.Errorf("failed to extract EC private key: %w", err)
	}
	w, err := wallets.NewFromPrivatekey(ecPriv.ToECDSA())
	if err != nil {
		return nil, fmt.Errorf("failed to create wallet: %w", err)
	}
	w.Bits = bitSize
	w.Mnemonic = mnemonic
	w.HDPath = wallets.DefaultBaseDerivationPathString
	return w, nil
}

func precomputedGTable() []byte {
	gTableOnce.Do(func() {
		curve := crypto.S256()
		buf := make([]byte, 32*256*64)

		baseX := new(big.Int).Set(curve.Params().Gx)
		baseY := new(big.Int).Set(curve.Params().Gy)

		for w := 0; w < 32; w++ {
			curX := new(big.Int).Set(baseX)
			curY := new(big.Int).Set(baseY)

			for b := 1; b < 256; b++ {
				writeAffinePoint(buf[(w*256+b)*64:], curX, curY)
				curX, curY = curve.Add(curX, curY, baseX, baseY)
			}
			// cur is now 256 * base = 2^(8*(w+1)) * G
			baseX, baseY = curX, curY
		}
		gTableBytes = buf
	})
	return gTableBytes
}

func writeAffinePoint(dst []byte, x, y *big.Int) {
	var xb, yb [32]byte
	x.FillBytes(xb[:])
	y.FillBytes(yb[:])
	// Convert 32-byte big-endian coordinates to 4 little-endian uint64 limbs (d[0] = LSB, d[3] = MSB).
	for i := 0; i < 4; i++ {
		srcOff := (3 - i) * 8
		binary.LittleEndian.PutUint64(dst[i*8:i*8+8], binary.BigEndian.Uint64(xb[srcOff:srcOff+8]))
		binary.LittleEndian.PutUint64(dst[32+i*8:32+i*8+8], binary.BigEndian.Uint64(yb[srcOff:srcOff+8]))
	}
}

func precomputedWordlist() ([]byte, []byte) {
	wordlistOnce.Do(func() {
		chars := make([]byte, 2048*8)
		lens := make([]byte, 2048)
		for i, w := range bip39.Words {
			if i >= 2048 {
				break
			}
			copy(chars[i*8:i*8+len(w)], w)
			lens[i] = byte(len(w))
		}
		wordCharsData = chars
		wordLensData = lens
	})
	return wordCharsData, wordLensData
}
