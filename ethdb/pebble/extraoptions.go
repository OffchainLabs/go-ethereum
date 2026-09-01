package pebble

import (
	"runtime"
	"time"
)

type ExtraOptions struct {
	SyncMode                    bool
	BytesPerSync                int
	L0CompactionFileThreshold   int
	L0CompactionThreshold       int
	L0StopWritesThreshold       int
	LBaseMaxBytes               int64
	MemTableNumber              int
	MaxConcurrentCompactions    func() int
	DisableAutomaticCompactions bool
	WALBytesPerSync             int
	WALDir                      string
	WALMinSyncInterval          func() time.Duration
	TargetByteDeletionRate      int
	Experimental                ExtraOptionsExperimental
	Levels                      []ExtraLevelOptions
}

type ExtraOptionsExperimental struct {
	L0CompactionConcurrency   int
	CompactionDebtConcurrency uint64
	ReadCompactionRate        int64
	ReadSamplingMultiplier    int64
	MaxWriterConcurrency      int
	ForceWriterParallelism    bool
}

type ExtraLevelOptions struct {
	BlockSize      int
	IndexBlockSize int
	TargetFileSize int64
}

// sanitize fills in defaults for unset fields and returns the options,
// allocating a fresh value when o is nil.
func (o *ExtraOptions) sanitize() *ExtraOptions {
	if o == nil {
		o = &ExtraOptions{}
	}
	if o.MemTableNumber <= 0 {
		o.MemTableNumber = 4
	}
	if o.MaxConcurrentCompactions == nil {
		o.MaxConcurrentCompactions = runtime.NumCPU
	}
	if o.Experimental.ReadSamplingMultiplier <= 0 {
		o.Experimental.ReadSamplingMultiplier = -1 // sanitize disabling and default to disabled
	}
	return o
}
