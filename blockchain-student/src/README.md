# Lab 4 · Source workspace

[Full README and setup instructions](../../README.md)

The parent directory, `blockchain-student`, is the GOPATH. Go detects GOROOT from the installation. With GOPATH set and GO111MODULE off, enter [blockchain](blockchain) and run `go test -run 4`. The sibling [labrpc](labrpc) package supplies the simulated network.

Start with [blockchain.go](blockchain/blockchain.go) for hashing and validation, then follow the peer methods for mining, approval and recovery. The [original tests](blockchain/test_test.go) drive the assignment. The [additional tests](blockchain/ledger_test.go) include the four-nonce demonstration.
