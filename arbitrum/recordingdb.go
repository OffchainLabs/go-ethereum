package arbitrum

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/consensus"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/rawdb"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethdb"
	"github.com/ethereum/go-ethereum/log"
	"github.com/ethereum/go-ethereum/metrics"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/ethereum/go-ethereum/triedb"
	"github.com/ethereum/go-ethereum/triedb/hashdb"
)

var (
	recordingDbSize       = metrics.NewRegisteredGauge("arb/validator/recordingdb/size", nil) // note: only updating when adding state, not when removing - but should be good enough
	recordingDbReferences = metrics.NewRegisteredGauge("arb/validator/recordingdb/references", nil)
)

type RecordingKV struct {
	inner         *triedb.Database
	diskDb        ethdb.KeyValueStore
	readDbEntries map[common.Hash][]byte
	mutex         sync.Mutex
	enableBypass  bool
}

func newRecordingKV(inner *triedb.Database, diskDb ethdb.KeyValueStore) *RecordingKV {
	return &RecordingKV{inner, diskDb, make(map[common.Hash][]byte), sync.Mutex{}, false}
}

func (db *RecordingKV) SyncKeyValue() error {
	return nil // recording KV doesn't support SyncKeyValue
}

func (db *RecordingKV) Has(key []byte) (bool, error) {
	return false, errors.New("recording KV doesn't support Has")
}

func (db *RecordingKV) DeleteRange(start, end []byte) error {
	return errors.New("recording KV doesn't support DeleteRange")
}

// Get may be called concurrently with other Get calls
func (db *RecordingKV) Get(key []byte) ([]byte, error) {
	var hash common.Hash
	var res []byte
	var err error
	if len(key) == 32 {
		copy(hash[:], key)
		res, err = db.inner.Node(hash)
	} else if len(key) == len(rawdb.CodePrefix)+32 && bytes.HasPrefix(key, rawdb.CodePrefix) {
		// Retrieving code
		copy(hash[:], key[len(rawdb.CodePrefix):])
		res, err = db.diskDb.Get(key)
	} else {
		err = fmt.Errorf("recording KV attempted to access non-hash key %v", hex.EncodeToString(key))
	}
	if err != nil {
		return nil, err
	}
	if db.enableBypass {
		return res, nil
	}
	if crypto.Keccak256Hash(res) != hash {
		return nil, fmt.Errorf("recording KV attempted to access non-hash key %v", hash)
	}
	db.mutex.Lock()
	defer db.mutex.Unlock()
	db.readDbEntries[hash] = res
	return res, nil
}

func (db *RecordingKV) Put(key []byte, value []byte) error {
	return errors.New("recording KV doesn't support Put")
}

func (db *RecordingKV) Delete(key []byte) error {
	return errors.New("recording KV doesn't support Delete")
}

func (db *RecordingKV) NewBatch() ethdb.Batch {
	if db.enableBypass {
		return db.diskDb.NewBatch()
	}
	log.Error("recording KV: attempted to create batch when bypass not enabled")
	return nil
}

func (db *RecordingKV) NewBatchWithSize(size int) ethdb.Batch {
	if db.enableBypass {
		return db.diskDb.NewBatchWithSize(size)
	}
	log.Error("recording KV: attempted to create batch when bypass not enabled")
	return nil
}

func (db *RecordingKV) NewIterator(prefix []byte, start []byte) ethdb.Iterator {
	if db.enableBypass {
		return db.diskDb.NewIterator(prefix, start)
	}
	log.Error("recording KV: attempted to create iterator when bypass not enabled")
	return nil
}

func (db *RecordingKV) Stat() (string, error) {
	return "", errors.New("recording KV doesn't support Stat")
}

func (db *RecordingKV) Compact(start []byte, limit []byte) error {
	return nil
}

func (db *RecordingKV) Close() error {
	return nil
}

func (db *RecordingKV) Release() {}

func (db *RecordingKV) GetRecordedEntries() map[common.Hash][]byte {
	return db.readDbEntries
}
func (db *RecordingKV) EnableBypass() {
	db.enableBypass = true
}

type RecordingChainContext struct {
	bc                     core.ChainContext
	minBlockNumberAccessed uint64
	initialBlockNumber     uint64
	initialBlockHash       common.Hash
}

// NewRecordingChainContext wraps a chain context and tracks the minimum block
// number accessed through header lookups.
func NewRecordingChainContext(inner core.ChainContext, header *types.Header) *RecordingChainContext {
	var (
		blockNumber uint64
		blockHash   common.Hash
	)
	if header != nil {
		blockNumber = header.Number.Uint64()
		blockHash = header.Hash()
	}
	return &RecordingChainContext{
		bc:                     inner,
		minBlockNumberAccessed: blockNumber,
		initialBlockNumber:     blockNumber,
		initialBlockHash:       blockHash,
	}
}

func (r *RecordingChainContext) Engine() consensus.Engine {
	return r.bc.Engine()
}

func (r *RecordingChainContext) Config() *params.ChainConfig {
	return r.bc.Config()
}

func (r *RecordingChainContext) GetHeader(hash common.Hash, num uint64) *types.Header {
	if num < r.minBlockNumberAccessed {
		r.minBlockNumberAccessed = num
	}
	return r.bc.GetHeader(hash, num)
}

func (r *RecordingChainContext) GetMinBlockNumberAccessed() uint64 {
	return r.minBlockNumberAccessed
}

func (r *RecordingChainContext) CurrentHeader() *types.Header {
	header := r.bc.CurrentHeader()
	if header != nil {
		num := header.Number.Uint64()
		if num < r.minBlockNumberAccessed {
			r.minBlockNumberAccessed = num
		}
	}
	return header
}

func (r *RecordingChainContext) GetHeaderByNumber(number uint64) *types.Header {
	if number < r.minBlockNumberAccessed {
		r.minBlockNumberAccessed = number
	}
	return r.bc.GetHeaderByNumber(number)
}

func (r *RecordingChainContext) GetHeaderByHash(hash common.Hash) *types.Header {
	header := r.bc.GetHeaderByHash(hash)
	if header != nil {
		num := header.Number.Uint64()
		if num < r.minBlockNumberAccessed {
			r.minBlockNumberAccessed = num
		}
	}
	return header
}

type RecordedHeaderPreimage struct {
	ParentHash common.Hash
	Preimage   []byte
}

type RecordedHeaderPreimageCache interface {
	GetRecordedHeaderPreimage(hash common.Hash) (RecordedHeaderPreimage, bool)
	AddRecordedHeaderPreimage(hash common.Hash, entry RecordedHeaderPreimage)
}

func AddRecordedHeaderPreimages(entries map[common.Hash][]byte, chainContext core.ChainContext, initialBlockHash common.Hash, initialBlockNumber uint64, minBlockNumber uint64) error {
	return AddRecordedHeaderPreimagesWithCache(entries, chainContext, initialBlockHash, initialBlockNumber, minBlockNumber, nil)
}

func AddRecordedHeaderPreimagesWithCache(entries map[common.Hash][]byte, chainContext core.ChainContext, initialBlockHash common.Hash, initialBlockNumber uint64, minBlockNumber uint64, cache RecordedHeaderPreimageCache) error {
	if minBlockNumber > initialBlockNumber {
		return nil
	}
	headerHash := initialBlockHash
	for headerNum := initialBlockNumber; ; headerNum-- {
		var entry RecordedHeaderPreimage
		var ok bool
		if cache != nil {
			entry, ok = cache.GetRecordedHeaderPreimage(headerHash)
		}
		if !ok {
			header := chainContext.GetHeader(headerHash, headerNum)
			if header == nil {
				return fmt.Errorf("failed to load header %d hash %s for recording", headerNum, headerHash)
			}
			encodedHeader, err := rlp.EncodeToBytes(header)
			if err != nil {
				return fmt.Errorf("error RLP encoding header %d hash %s: %w", headerNum, headerHash, err)
			}
			entry = RecordedHeaderPreimage{
				ParentHash: header.ParentHash,
				Preimage:   encodedHeader,
			}
			if cache != nil {
				cache.AddRecordedHeaderPreimage(headerHash, entry)
			}
		}
		entries[headerHash] = entry.Preimage
		if headerNum == minBlockNumber {
			return nil
		}
		headerHash = entry.ParentHash
	}
}

type RecordingDatabaseConfig struct {
	TrieDirtyCache int
	TrieCleanCache int
}

type RecordingDatabase struct {
	config     *RecordingDatabaseConfig
	db         state.Database
	bc         *core.BlockChain
	mutex      sync.Mutex // protects StateFor and Dereference
	references int64
}

func NewRecordingDatabase(config *RecordingDatabaseConfig, ethdb ethdb.Database, blockchain *core.BlockChain) *RecordingDatabase {
	hashConfig := *hashdb.Defaults
	hashConfig.CleanCacheSize = config.TrieCleanCache
	trieConfig := triedb.Config{
		Preimages: false,
		HashDB:    &hashConfig,
	}
	return &RecordingDatabase{
		config: config,
		db:     state.NewDatabase(triedb.NewDatabase(ethdb, &trieConfig), nil),
		bc:     blockchain,
	}
}

// Normal geth state.New + Reference is not atomic vs Dereference. This one is.
// This function does not recreate a state
func (r *RecordingDatabase) StateFor(header *types.Header) (*state.StateDB, error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	sdb, err := state.NewRecording(header.Root, r.db)
	if err == nil {
		r.referenceRootLockHeld(header.Root)
	}
	return sdb, err
}

func (r *RecordingDatabase) Dereference(header *types.Header) {
	if header != nil {
		r.dereferenceRoot(header.Root)
	}
}

func (r *RecordingDatabase) WriteStateToDatabase(header *types.Header) error {
	if header != nil {
		return r.db.TrieDB().Commit(header.Root, true)
	}
	return nil
}

// lock must be held when calling that
func (r *RecordingDatabase) referenceRootLockHeld(root common.Hash) {
	r.references++
	recordingDbReferences.Update(r.references)
	r.db.TrieDB().Reference(root, common.Hash{})
}

func (r *RecordingDatabase) dereferenceRoot(root common.Hash) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.references--
	recordingDbReferences.Update(r.references)
	r.db.TrieDB().Dereference(root)
}

func (r *RecordingDatabase) addStateVerify(statedb *state.StateDB, block *types.Block) (*state.StateDB, error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	arbosVersion := types.DeserializeHeaderExtraInformation(block.Header()).ArbOSFormatVersion
	rules := r.bc.Config().Rules(block.Number(), block.Difficulty().Sign() == 0, block.Time(), arbosVersion)
	result, err := statedb.Commit(rules, block.NumberU64())
	if err != nil {
		return nil, err
	}
	if expected := block.Root(); result != expected {
		return nil, fmt.Errorf("bad root hash expected: %v got: %v", expected, result)
	}
	r.referenceRootLockHeld(result)

	_, size, _ := r.db.TrieDB().Size()
	limit := common.StorageSize(r.config.TrieDirtyCache) * 1024 * 1024
	recordingDbSize.Update(int64(size))
	if size > limit {
		log.Info("Recording DB: flushing to disk", "size", size, "limit", limit)
		r.db.TrieDB().Cap(limit - ethdb.IdealBatchSize)
		_, size, _ = r.db.TrieDB().Size()
		recordingDbSize.Update(int64(size))
	}
	return state.New(result, statedb.Database())
}

func (r *RecordingDatabase) PrepareRecording(ctx context.Context, lastBlockHeader *types.Header, logFunc StateBuildingLogFunction) (*state.StateDB, core.ChainContext, *RecordingKV, error) {
	_, err := r.GetOrRecreateState(ctx, lastBlockHeader, logFunc)
	if err != nil {
		return nil, nil, nil, err
	}
	finalDereference := lastBlockHeader // dereference in case of error
	defer func() { r.Dereference(finalDereference) }()
	recordingKeyValue := newRecordingKV(r.db.TrieDB(), r.db.DiskDB())

	recordingStateDatabase := state.NewDatabase(triedb.NewDatabase(rawdb.WrapDatabaseWithWasm(rawdb.NewDatabase(recordingKeyValue), r.db.CodeDB().WasmStore()), nil), nil)
	var prevRoot common.Hash
	if lastBlockHeader != nil {
		prevRoot = lastBlockHeader.Root
	}
	recordingStateDb, err := state.NewRecording(prevRoot, recordingStateDatabase)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to create recordingStateDb: %w", err)
	}
	recordingStateDb.StartRecording()
	var recordingChainContext *RecordingChainContext
	if lastBlockHeader != nil {
		if !lastBlockHeader.Number.IsUint64() {
			return nil, nil, nil, errors.New("block number not uint64")
		}
		recordingChainContext = NewRecordingChainContext(r.bc, lastBlockHeader)
	}
	finalDereference = nil
	return recordingStateDb, recordingChainContext, recordingKeyValue, nil
}

func (r *RecordingDatabase) PreimagesFromRecording(chainContextIf core.ChainContext, recordingDb *RecordingKV) (map[common.Hash][]byte, error) {
	entries := recordingDb.GetRecordedEntries()
	recordingChainContext, ok := chainContextIf.(*RecordingChainContext)
	if (recordingChainContext == nil) || (!ok) {
		return nil, errors.New("recordingChainContext invalid")
	}

	if err := AddRecordedHeaderPreimages(entries, r.bc, recordingChainContext.initialBlockHash, recordingChainContext.initialBlockNumber, recordingChainContext.GetMinBlockNumberAccessed()); err != nil {
		return nil, err
	}
	return entries, nil
}

func (r *RecordingDatabase) GetOrRecreateState(ctx context.Context, header *types.Header, logFunc StateBuildingLogFunction) (*state.StateDB, error) {
	stateFor := func(header *types.Header) (*state.StateDB, StateReleaseFunc, error) {
		state, err := r.StateFor(header)
		// we don't use the release functor pattern here yet
		return state, NoopStateRelease, err
	}
	state, currentHeader, _, err := FindLastAvailableState(ctx, r.bc, stateFor, header, logFunc, -1)
	if err != nil {
		return nil, err
	}
	if currentHeader == header {
		return state, nil
	}
	lastRoot := currentHeader.Root
	defer func() {
		if (lastRoot != common.Hash{}) {
			r.dereferenceRoot(lastRoot)
		}
	}()
	blockToRecreate := currentHeader.Number.Uint64() + 1
	prevHash := currentHeader.Hash()
	returnedBlockNumber := header.Number.Uint64()
	for ctx.Err() == nil {
		var block *types.Block
		state, block, _, err = AdvanceStateByBlock(ctx, r.bc, state, blockToRecreate, prevHash, logFunc, vm.Config{})
		if err != nil {
			return nil, err
		}
		prevHash = block.Hash()
		state, err = r.addStateVerify(state, block)
		if err != nil {
			return nil, fmt.Errorf("failed committing state for block %d : %w", blockToRecreate, err)
		}
		r.dereferenceRoot(lastRoot)
		lastRoot = block.Root()
		if blockToRecreate >= returnedBlockNumber {
			if block.Hash() != header.Hash() {
				return nil, fmt.Errorf("blockHash doesn't match when recreating number: %d expected: %v got: %v", blockToRecreate, header.Hash(), block.Hash())
			}
			// don't dereference this one
			lastRoot = common.Hash{}
			return state, nil
		}
		blockToRecreate++
	}
	return nil, ctx.Err()
}

func (r *RecordingDatabase) ReferenceCount() int64 {
	return r.references
}
