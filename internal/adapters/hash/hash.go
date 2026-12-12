// Package hash is the content hash adapter: BLAKE3 (SIMD where the CPU has it).
package hash

import (
	"hash"

	"github.com/zeebo/blake3"

	"github.com/brushknight/mergefs/internal/ports/out"
)

// BLAKE3 implements out.Hasher.
type BLAKE3 struct{}

var _ out.Hasher = BLAKE3{}

// New returns a fresh 256-bit BLAKE3 hash.
func (BLAKE3) New() hash.Hash { return blake3.New() }
