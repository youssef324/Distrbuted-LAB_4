package blockchain

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"testing"
	"time"
)

func exampleBlock(parent Block, timestamp int64, data string, miner int) Block {
	b := Block{Index: parent.Index + 1, PrevHash: parent.Hash, Timestamp: timestamp, Data: data, Miner: miner}
	for {
		sum := b.digest()
		if meetsTarget(sum, 2) {
			b.Hash = hex.EncodeToString(sum[:])
			return b
		}
		b.Nonce++
	}
}

func TestBinaryDifficulty(t *testing.T) {
	for _, tc := range []struct {
		first, second byte
		difficulty    int
		want          bool
	}{
		{0xff, 0, 0, true}, {0x08, 0, 4, true}, {0x16, 0, 4, false},
		{0, 0x3f, 10, true}, {0, 0x40, 10, false}, {0, 0, 256, true},
	} {
		if meetsTarget([sha256.Size]byte{tc.first, tc.second}, tc.difficulty) != tc.want {
			t.Fatalf("wrong bit count for %+v", tc)
		}
	}
}

func TestInvalidBlocks(t *testing.T) {
	g := genesis()
	b := exampleBlock(g, 10, "A|B", 0)
	if !b.validAfter(g, 2) {
		t.Fatal("valid block rejected")
	}
	for name, change := range map[string]func(*Block){
		"index":   func(b *Block) { b.Index++ },
		"link":    func(b *Block) { b.PrevHash = "bad" },
		"payload": func(b *Block) { b.Data += "!" },
		"miner":   func(b *Block) { b.Miner++ },
		"time":    func(b *Block) { b.Timestamp++ },
		"nonce":   func(b *Block) { b.Nonce++ },
		"hash":    func(b *Block) { b.Hash = "00" },
	} {
		copy := b
		change(&copy)
		if copy.validAfter(g, 2) {
			t.Errorf("accepted edited %s", name)
		}
	}
	// A correctly recomputed digest still has to meet the target.
	for {
		b.Nonce++
		sum := b.digest()
		if !meetsTarget(sum, 2) {
			b.Hash = hex.EncodeToString(sum[:])
			break
		}
	}
	if b.validAfter(g, 2) {
		t.Fatal("accepted insufficient proof")
	}
}

func TestChainChoice(t *testing.T) {
	g := genesis()
	a, b := exampleBlock(g, 10, "a", 0), exampleBlock(g, 20, "b", 1)
	short := []Block{g, a}
	other := []Block{g, b}
	long := []Block{g, b, exampleBlock(b, 30, "c", 1)}
	if !betterChain(short, other) || betterChain(other, short) || !betterChain(long, short) {
		t.Fatal("incorrect length or timestamp priority")
	}
	if !validChain(long, 2, 2) || validChain(long, 2, 1) || validChain(nil, 2, 2) {
		t.Fatal("invalid peer or chain check")
	}
	long[1].Data = "tampered"
	if validChain(long, 2, 2) {
		t.Fatal("invalid history accepted")
	}
	short[0].Data = "modified"
	if validChain(short, 2, 2) {
		t.Fatal("wrong genesis accepted")
	}
}

func TestApprovalAndReward(t *testing.T) {
	cfg := make_config(t, 3)
	defer cfg.cleanup()
	p := cfg.blockchainPeers[0]
	b := exampleBlock(genesis(), 20, "later", 0)
	var r AddBlockReply
	p.AddBlock(&AddBlockArgs{Block: b}, &r)
	if n, _ := p.GetState(); !r.Approved || n != 1 || p.Balance() != 0 {
		t.Fatal("vote changed ledger")
	}
	for i := 0; i < 2; i++ {
		p.AddBlock(&AddBlockArgs{Block: b, Commit: true}, &r)
	}
	if n, _ := p.GetState(); n != 2 || p.Balance() != 1 {
		t.Fatal("duplicate commit counted")
	}
	a := exampleBlock(genesis(), 10, "earlier", 1)
	p.AddBlock(&AddBlockArgs{Block: a, Commit: true}, &r)
	p.AddBlock(&AddBlockArgs{Block: b, Commit: true}, &r)
	if n, h := p.GetState(); n != 2 || h != a.Hash || r.Approved || p.Balance() != 0 {
		t.Fatal("wrong sibling or stale reward")
	}
	var snapshot DownloadBlockchainReply
	p.DownloadBlockchain(&DownloadBlockchainArgs{}, &snapshot)
	snapshot.Chain[1].Hash = "edited"
	if _, h := p.GetState(); h != a.Hash {
		t.Fatal("snapshot aliases ledger")
	}
}

func TestConcurrentBroadcasts(t *testing.T) {
	cfg := make_config(t, 4)
	defer cfg.cleanup()
	var winner Block
	var wg sync.WaitGroup
	for i, p := range cfg.blockchainPeers {
		b := exampleBlock(genesis(), int64(100-i), "race", i)
		p.mu.Lock()
		p.pending = &b
		p.mu.Unlock()
		winner = b
	}
	for _, p := range cfg.blockchainPeers {
		wg.Add(1)
		go func(p *Blockchain) { defer wg.Done(); p.BroadcastNewBlock() }(p)
	}
	wg.Wait()
	for i, p := range cfg.blockchainPeers {
		if n, h := p.GetState(); n != 2 || h != winner.Hash {
			t.Fatalf("node %d missed earliest proposal", i)
		}
	}
}

func TestMinorityCannotCommit(t *testing.T) {
	cfg := make_config(t, 3)
	defer cfg.cleanup()
	cfg.net.LongDelays(false)
	cfg.disconnect(0)
	p := cfg.blockchainPeers[0]
	p.CreateNewBlock(&CreateNewBlockArgs{"isolated"}, &CreateNewBlockReply{})
	cfg.BroadcastNewBlock(0)
	if n, _ := p.GetState(); n != 1 || p.Balance() != 0 {
		t.Fatal("isolated miner committed")
	}
}

func TestStartupDownload(t *testing.T) {
	cfg := make_config(t, 3)
	defer cfg.cleanup()
	p := cfg.blockchainPeers[0]
	p.CreateNewBlock(&CreateNewBlockArgs{"before restart"}, &CreateNewBlockReply{})
	cfg.BroadcastNewBlock(0)
	_, want := p.GetState()
	cfg.start1(2, 2)
	cfg.connect(2)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if n, h := cfg.blockchainPeers[2].GetState(); n == 2 && h == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("restarted peer did not catch up")
}

// Fixed timestamp makes the worked example in the report reproducible.
func TestMiningWalkthrough(t *testing.T) {
	b := Block{Index: 1, PrevHash: GENESIS_HASH, Timestamp: 103, Miner: 0, Data: "Node0 mine"}
	for _, prefix := range []string{"e46cdd2c", "ba8de450", "f7ca6dfe", "382fcabe"} {
		sum := b.digest()
		valid := meetsTarget(sum, 2)
		t.Logf("nonce=%d  hash=%x...  first byte=%08b  valid=%t", b.Nonce, sum[:4], sum[0], valid)
		if hex.EncodeToString(sum[:4]) != prefix || valid != (b.Nonce == 3) {
			t.Fatal("unexpected digest or target")
		}
		b.Nonce++
	}
}

// A connected peer can veto a proposal even when the other two votes suffice
// for a majority. Keep the existing branch earlier than the new proposal.
func TestExplicitVeto(t *testing.T) {
	cfg := make_config(t, 3)
	defer cfg.cleanup()
	p := cfg.blockchainPeers[0]
	p.CreateNewBlock(&CreateNewBlockArgs{"candidate"}, &CreateNewBlockReply{})
	earlierTip := exampleBlock(genesis(), 1, "existing", 2)
	cfg.blockchainPeers[2].AddBlock(&AddBlockArgs{Block: earlierTip, Commit: true}, &AddBlockReply{})
	cfg.BroadcastNewBlock(0)
	for i, peer := range cfg.blockchainPeers[:2] {
		var snap DownloadBlockchainReply
		peer.DownloadBlockchain(&DownloadBlockchainArgs{}, &snap)
		if len(snap.Chain) > 1 && snap.Chain[1] != earlierTip {
			t.Fatalf("peer %d committed vetoed proposal", i)
		}
	}
}
