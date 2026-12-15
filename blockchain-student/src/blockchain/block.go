package blockchain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/bits"
)

const GENESIS_HASH = "816534932c2b7154836da6afc367695e6337db8a921823784c14378abed4f7d7"

// Exported fields travel over labrpc using gob. Timestamp is Unix nanoseconds.
type Block struct {
	Index     int
	PrevHash  string
	Timestamp int64
	Miner     int
	Data      string
	Nonce     uint64
	Hash      string
}

func genesis() Block {
	return Block{Hash: GENESIS_HASH, Miner: -1}
}

// Hash every field except the result itself. Length prefixes delimit arbitrary data.
func (b Block) digest() [sha256.Size]byte {
	input := fmt.Sprintf("%d|%d:%s|%d|%d|%d:%s|%d",
		b.Index, len(b.PrevHash), b.PrevHash, b.Timestamp, b.Miner,
		len(b.Data), b.Data, b.Nonce)
	return sha256.Sum256([]byte(input))
}

// Difficulty counts binary zeros, including partial bytes.
func meetsTarget(sum [sha256.Size]byte, difficulty int) bool {
	zeros := 0
	for _, v := range sum {
		zeros += bits.LeadingZeros8(v)
		if v != 0 {
			break
		}
	}
	return zeros >= difficulty
}

func (b Block) validAfter(parent Block, difficulty int) bool {
	if b.Index != parent.Index+1 || b.PrevHash != parent.Hash || b.Miner < 0 {
		return false
	}
	sum := b.digest()
	return meetsTarget(sum, difficulty) && b.Hash == hex.EncodeToString(sum[:])
}

func validChain(chain []Block, difficulty, peers int) bool {
	if len(chain) == 0 || chain[0] != genesis() {
		return false
	}
	for i := 1; i < len(chain); i++ {
		if chain[i].Miner >= peers || !chain[i].validAfter(chain[i-1], difficulty) {
			return false
		}
	}
	return true
}

// A hash tie-break keeps the ordering deterministic even for equal clocks.
func earlier(a, b Block) bool {
	return a.Timestamp < b.Timestamp || (a.Timestamp == b.Timestamp && a.Hash < b.Hash)
}

func betterChain(a, b []Block) bool {
	if len(a) != len(b) {
		return len(a) > len(b)
	}
	return len(a) > 0 && earlier(a[len(a)-1], b[len(b)-1])
}
