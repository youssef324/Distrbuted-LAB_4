package blockchain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/bits"
	"sync"
	"time"

	"labrpc"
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

// The mutex covers the chain and the one pending proposal on this peer.
// Mining and outgoing RPCs always run outside the critical section.
type Blockchain struct {
	mu         sync.Mutex
	peers      []*labrpc.ClientEnd
	me         int
	difficulty int
	chain      []Block
	pending    *Block
	stop       chan struct{}
	once       sync.Once
}

func (bc *Blockchain) Kill() { bc.once.Do(func() { close(bc.stop) }) }

func (bc *Blockchain) createGenesisBlock() { bc.chain = []Block{genesis()} }

type CreateNewBlockArgs struct{ BlockData string }
type CreateNewBlockReply struct{ Mined bool }

// CreateNewBlock leaves the ledger untouched until the tester requests broadcast.
func (bc *Blockchain) CreateNewBlock(args *CreateNewBlockArgs, reply *CreateNewBlockReply) {
	reply.Mined = false
	bc.mu.Lock()
	tip := bc.chain[len(bc.chain)-1]
	bc.mu.Unlock()

	b := Block{Index: tip.Index + 1, PrevHash: tip.Hash, Miner: bc.me,
		Timestamp: time.Now().UnixNano(), Data: args.BlockData}
	for {
		select {
		case <-bc.stop:
			return
		default:
		}
		sum := b.digest()
		if meetsTarget(sum, bc.difficulty) {
			b.Hash = hex.EncodeToString(sum[:])
			break
		}
		b.Nonce++
	}
	bc.mu.Lock()
	defer bc.mu.Unlock()
	if bc.accepts(b) {
		bc.pending = &b
		reply.Mined = true
	}
}

type DownloadBlockchainArgs struct{}
type DownloadBlockchainReply struct{ Chain []Block }

func (bc *Blockchain) DownloadBlockchain(_ *DownloadBlockchainArgs, reply *DownloadBlockchainReply) {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	reply.Chain = append([]Block(nil), bc.chain...)
}

// Query peers concurrently so one offline endpoint does not delay other calls.
// Recheck against the live chain under the lock before replacing it.
func (bc *Blockchain) DownloadBlockchainFromPeers() {
	results := make(chan []Block, len(bc.peers))
	n := 0
	for id, peer := range bc.peers {
		if id == bc.me {
			continue
		}
		n++
		go func(p *labrpc.ClientEnd) {
			var reply DownloadBlockchainReply
			if !p.Call("Blockchain.DownloadBlockchain", &DownloadBlockchainArgs{}, &reply) {
				results <- nil
				return
			}
			results <- reply.Chain
		}(peer)
	}
	var best []Block
	for i := 0; i < n; i++ {
		select {
		case <-bc.stop:
			return
		case chain := <-results:
			if betterChain(chain, best) && validChain(chain, bc.difficulty, len(bc.peers)) {
				best = chain
			}
		}
	}
	bc.mu.Lock()
	defer bc.mu.Unlock()
	if betterChain(best, bc.chain) {
		bc.chain = best
		bc.discardStale()
	}
}

type AddBlockArgs struct {
	Block  Block
	Commit bool // false = validate only, true = apply the approved proposal
}
type AddBlockReply struct{ Approved bool }

// Caller holds mu. A competing sibling can replace the tip, never its ancestors.
func (bc *Blockchain) accepts(b Block) bool {
	tip := bc.chain[len(bc.chain)-1]
	switch {
	case b.Miner < 0 || b.Miner >= len(bc.peers):
		return false
	case b.Index == tip.Index+1:
		return b.validAfter(tip, bc.difficulty)
	case b.Index == tip.Index && tip.Index > 0:
		return b == tip || (earlier(b, tip) && b.validAfter(bc.chain[len(bc.chain)-2], bc.difficulty))
	default:
		return false
	}
}

func (bc *Blockchain) discardStale() {
	if bc.pending != nil && !bc.accepts(*bc.pending) {
		bc.pending = nil
	}
}

func (bc *Blockchain) AddBlock(args *AddBlockArgs, reply *AddBlockReply) {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	b := args.Block
	reply.Approved = bc.accepts(b)
	if !args.Commit || !reply.Approved {
		return
	}
	if b.Index == len(bc.chain) {
		bc.chain = append(bc.chain, b)
	} else {
		bc.chain[b.Index] = b
	}
	bc.discardStale()
}

// solicit sends the same request to each remote peer. A failed RPC is distinct
// from a successful RPC carrying an explicit rejection.
func solicit(peers []*labrpc.ClientEnd, args AddBlockArgs) ([]*labrpc.ClientEnd, bool) {
	type vote struct {
		peer              *labrpc.ClientEnd
		reached, approved bool
	}
	votes := make(chan vote, len(peers))
	for _, peer := range peers {
		go func(p *labrpc.ClientEnd) {
			var reply AddBlockReply
			ok := p.Call("Blockchain.AddBlock", &args, &reply)
			votes <- vote{p, ok, reply.Approved}
		}(peer)
	}
	var approved []*labrpc.ClientEnd
	unanimous := true
	for range peers {
		v := <-votes
		if !v.reached {
			continue
		}
		if !v.approved {
			unanimous = false
			continue
		}
		approved = append(approved, v.peer)
	}
	return approved, unanimous
}

func (bc *Blockchain) BroadcastNewBlock() {
	bc.mu.Lock()
	if bc.pending == nil {
		bc.mu.Unlock()
		return
	}
	b := *bc.pending
	bc.pending = nil
	bc.mu.Unlock()

	var others []*labrpc.ClientEnd
	for id, p := range bc.peers {
		if id != bc.me {
			others = append(others, p)
		}
	}
	args := AddBlockArgs{Block: b}
	approved, unanimous := solicit(others, args)
	// The reconnect test requires progress with one of four nodes offline.
	// Require every responding peer to agree, plus a majority including self.
	if !unanimous || 1+len(approved) <= len(bc.peers)/2 {
		return
	}

	args.Commit = true
	var local AddBlockReply
	bc.AddBlock(&args, &local) // revalidate in case another broadcast won the race
	if local.Approved {
		solicit(approved, args)
	}
}

func (bc *Blockchain) GetState() (int, string) {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	return len(bc.chain), bc.chain[len(bc.chain)-1].Hash
}

// Derive the wallet from accepted blocks so switching chains removes lost rewards.
func (bc *Blockchain) Balance() int {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	coins := 0
	for _, b := range bc.chain[1:] {
		if b.Miner == bc.me {
			coins++
		}
	}
	return coins
}

func (bc *Blockchain) commands(command chan string) {
	for {
		select {
		case <-bc.stop:
			return
		case cmd, ok := <-command:
			if !ok {
				return
			}
			switch cmd {
			case "Broadcast":
				bc.BroadcastNewBlock()
			case "DownloadBlockchain":
				bc.DownloadBlockchainFromPeers()
			}
			select {
			case command <- "Done":
			case <-bc.stop:
				return
			}
		}
	}
}

func Make(peers []*labrpc.ClientEnd, me int, difficulty int, command chan string) *Blockchain {
	if difficulty < 0 || difficulty > sha256.Size*8 {
		panic("difficulty outside SHA-256 range")
	}
	bc := &Blockchain{peers: peers, me: me, difficulty: difficulty, stop: make(chan struct{})}
	bc.createGenesisBlock()
	go bc.commands(command)
	// The harness registers and connects the new server just after Make returns.
	go func() {
		select {
		case <-time.After(25 * time.Millisecond):
			bc.DownloadBlockchainFromPeers()
		case <-bc.stop:
		}
	}()
	return bc
}
