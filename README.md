# Lab 4 · Blockchain Ledger in Go

**Alexandria National University · College of Computing · Cyber Security Program**  
00304N Distributed Processing · Dr. Laurine Armeya

Each peer keeps a copy of the same ledger. A miner searches for a valid hash, asks the other peers to verify it and earns one coin if its block stays on the chain. The supplied `labrpc` network runs the peers inside one Go test process.

[Lab report](Lab4-Report.pdf) · [Team roster](group.txt) · [Peer implementation](blockchain-student/src/blockchain/blockchain.go) · [Block and hash rules](blockchain-student/src/blockchain/block.go)

## Run the assignment

Start in the repository root, the directory containing `blockchain-student`. The starter imports `labrpc` by its local package name, so these commands use GOPATH mode. The tested toolchain is **Go 1.25.5 on Linux amd64**. Go's standard library and the supplied RPC package are sufficient.

**Windows PowerShell**

```powershell
go version
$env:GOPATH = (Resolve-Path .\blockchain-student).Path
$env:GO111MODULE = "off"
Set-Location .\blockchain-student\src\blockchain
go env GOPATH GOROOT
go test -run 4
```

**Linux, macOS or WSL**

```bash
go version
export GOPATH="$PWD/blockchain-student"
export GO111MODULE=off
cd "$GOPATH/src/blockchain"
go env GOPATH GOROOT
go test -run 4
```

`GOROOT` points to the Go installation, such as `/usr/local/go` or `C:\Program Files\Go`. Let Go detect it. `GOPATH` must point to the directory **above** `src`. The environment changes above last for this shell session. If Go cannot find `labrpc`, check that `GOPATH/src/labrpc/labrpc.go` exists. The test suite drives the program, so there is no separate server to launch.

### Demo commands

Run these from `blockchain-student/src/blockchain`.

| Command | What to watch |
| --- | --- |
| `go test -v -run '^TestMiningWalkthrough$'` | The first four SHA-256 attempts on identical data |
| `go test -v -run '^TestBasicMine4$'` | Mining leaves length 1 until broadcast, then all three lengths are 2 |
| `go test -v -run '^TestConsensus4$'` | Four miners agree on one block and one final hash |
| `go test -v -run '^TestReconnectConsensus4$'` | Node 3 downloads two missing blocks after reconnecting |
| `go test -v -count=1` | All five supplied tests and nine additional tests |
| `go test -race -count=1` | Full suite with race detection on a supported system with cgo and a C compiler |
| `go vet ./...` | Static checks |

The simulator deliberately delays failed RPCs. The reconnect test can take several seconds.

## Follow one block through the code

1. **Start.** `Make` gives every node the same genesis block at index 0 with the provided `GENESIS_HASH`. The chain length is already 1. A background download attempts to catch up after registration.
2. **Mine.** `CreateNewBlock` takes a snapshot of the tip and sets the candidate's index, previous hash, time, miner and data. It varies a nonce until SHA-256 starts with enough zero bits. The result stays in `pending`.
3. **Vote.** `BroadcastNewBlock` sends `AddBlock` with `Commit=false`. Each peer checks the miner, position, parent hash, recalculated digest and proof of work. A vote leaves the chain unchanged.
4. **Commit.** Every responding node must approve. A strict majority of all configured nodes, counting the miner, must participate. The miner checks again locally and sends `Commit=true` to approving peers. Duplicate delivery is idempotent.
5. **Reward.** `Balance` counts the miner's non-genesis blocks on its current chain. A losing proposal earns nothing. Replacing a block removes its reward automatically.

### Why nonce 3 works

The reproducible test uses index 1, the supplied genesis hash, timestamp 103, miner 0 and data `Node0 mine`. It hashes the UTF-8 bytes of the following format, with lengths in bytes and decimal integers.

```text
index|parentLength:parentHash|timestamp|miner|dataLength:data|nonce
```

| Nonce | SHA-256 prefix | First byte in binary | Difficulty 2 |
| ---: | --- | --- | --- |
| 0 | `e46cdd2c` | `11100100` | Fail |
| 1 | `ba8de450` | `10111010` | Fail |
| 2 | `f7ca6dfe` | `11110111` | Fail |
| 3 | `382fcabe` | `00111000` | Pass |

The last hash starts with a hexadecimal 3. Its first **two bits** are both zero. The timestamp is fixed only in this demo. Actual mining uses Unix nanoseconds, so a different nonce will usually win.

## Agreement and recovery

- **Competing blocks.** For two valid children of the same parent, the earlier timestamp wins, even if its message arrives later. Equal timestamps use the lexicographically smaller hash. Only a competing tip can be replaced directly.
- **Offline nodes.** The handout asks for unanimous approval. The original reconnect test also requires three of four nodes to advance while the fourth is offline. An explicit rejection vetoes the block. A failed RPC counts as unavailable. Requiring a majority prevents an isolated miner from advancing alone.
- **Chain download.** `DownloadBlockchainFromPeers` requests snapshots concurrently. It verifies genesis and every link of a candidate before adopting it. Longer valid histories win. Equal lengths use the earlier tip, then the smaller hash. A stale pending block is discarded.
- **Concurrency.** The mutex protects local state. Hash searching and outgoing RPCs happen without that lock. The tester sends `Broadcast` and `DownloadBlockchain` over a command channel and waits for `Done`.
- **Limits.** Peers are trusted, timestamps depend on local clocks and state lives in memory. A lost commit message can leave copies temporarily out of sync. An explicit download can repair that difference. The lab provides no durable transaction log or Byzantine fault tolerance.

## Files

| Path relative to the repository root | Purpose |
| --- | --- |
| `blockchain-student/src/blockchain/block.go` | Block fields, genesis, digest, difficulty and chain comparison |
| `blockchain-student/src/blockchain/blockchain.go` | Mining, voting, commit, rewards, synchronization and commands |
| `blockchain-student/src/blockchain/config.go` | Original network setup and tester commands, unchanged |
| `blockchain-student/src/blockchain/test_test.go` | Original five grading tests, unchanged |
| `blockchain-student/src/blockchain/ledger_test.go` | Nine extra checks including the worked example, veto and recovery |
| `blockchain-student/src/labrpc/labrpc.go` | Original simulated transport, unchanged |
| `Lab4-Report.pdf` | Design, worked example, test evidence and limitations |
| `group.txt`, `Team members.txt` | Identical rosters with the three student IDs |

## Team

| Student | ID |
| --- | --- |
| Youssef Ayman Makram | 2305085 |
| Ahmed Mohamed el-Safy | 2305075 |
| Youssef Ali Hassan | 2305261 |
