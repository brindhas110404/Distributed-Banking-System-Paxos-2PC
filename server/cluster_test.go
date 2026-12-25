package server

import (
	"distributed-banking/shared"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// These tests start a real three-server Paxos cluster (S1..S3 on ports
// 5001..5003) and drive it over net/rpc, the same way the client does.

var (
	clusterOnce sync.Once
	clusterErr  error
)

func startCluster(t *testing.T) {
	t.Helper()
	clusterOnce.Do(func() {
		dir, err := os.MkdirTemp("", "banking-cluster")
		if err != nil {
			clusterErr = err
			return
		}
		old, _ := os.Getwd()
		os.Chdir(dir)
		defer os.Chdir(old)
		shared.InitializeServerToClusterMapping(map[string][]string{"C1": {"S1", "S2", "S3"}})
		shared.SetServersPerCluster(3)
		for i := 1; i <= 3; i++ {
			id := fmt.Sprintf("S%d", i)
			s := StartServerRPC(id, fmt.Sprintf(":%d", 5000+i), "C1", []int{1, 2, 3})
			if s == nil {
				clusterErr = fmt.Errorf("server %s did not start", id)
				return
			}
			// The database path is relative (db_S1.db). Other tests change the
			// working directory, so keep each server on its one open connection
			// instead of letting the pool open a new file somewhere else.
			s.Database.DB.SetMaxOpenConns(1)
		}
		time.Sleep(100 * time.Millisecond)
	})
	if clusterErr != nil {
		t.Fatal(clusterErr)
	}
}

func call(t *testing.T, id, method string, args, reply any) {
	t.Helper()
	addr, _ := shared.ServerAddresses(id)
	c, err := shared.GetRPCClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Call(fmt.Sprintf("Server.%s.%s", id, method), args, reply); err != nil {
		t.Fatal(err)
	}
}

func balanceOn(t *testing.T, id string, client int) int {
	var b int
	call(t, id, "GetBalance", client, &b)
	return b
}

var txSeq int

// transfer asks the leader to run one Paxos round. IDs are unique per call so
// the tests also pass when run repeatedly (go test -count=N).
func transfer(t *testing.T, leader string, src, dst, amount int, active []string) string {
	txSeq++
	var reply string
	req := TransactionRequest{
		Transaction: shared.Transaction{TransactionID: fmt.Sprintf("tx-%d-%d", time.Now().UnixNano(), txSeq),
			Source: src, Destination: dst, Amount: amount, Status: "committed"},
		ActiveServers: active,
	}
	call(t, leader, "HandleTransaction", req, &reply)
	return reply
}

func balances(t *testing.T, id string) [3]int {
	return [3]int{balanceOn(t, id, 1), balanceOn(t, id, 2), balanceOn(t, id, 3)}
}

func TestClusterReplicatesTransferAndRecoversLaggingServer(t *testing.T) {
	startCluster(t)
	all := []string{"S1", "S2", "S3"}
	start := balances(t, "S1")
	for _, id := range all {
		if balances(t, id) != start {
			t.Fatalf("replicas disagree before the test: %s has %v, S1 has %v", id, balances(t, id), start)
		}
	}

	// The three transfers form a loop (1 -> 2 -> 3 -> 1, amount 2 each), so
	// every client ends where it started and the test can run repeatedly.

	// 1. With every server up, a transfer of 2 from client 1 to 2 lands on all replicas.
	if r := transfer(t, "S1", 1, 2, 2, all); r == "" {
		t.Fatal("leader did not confirm the transfer")
	}
	want := [3]int{start[0] - 2, start[1] + 2, start[2]}
	for _, id := range all {
		if got := balances(t, id); got != want {
			t.Fatalf("%s balances %v, want %v", id, got, want)
		}
	}

	// 2. S3 is down: S1 and S2 (a majority) still commit 2 -> 3, amount 2.
	transfer(t, "S1", 2, 3, 2, []string{"S1", "S2"})
	behind := want
	want = [3]int{want[0], want[1] - 2, want[2] + 2}
	if got := balances(t, "S2"); got != want {
		t.Fatalf("majority should have committed while S3 was down: S2 %v, want %v", got, want)
	}
	if got := balances(t, "S3"); got != behind {
		t.Fatalf("S3 was down and should not have the second transfer yet: %v, want %v", got, behind)
	}

	// 3. S3 comes back. The next round's prepare phase hands it the missed
	// history, so it catches up exactly once and then applies 3 -> 1, amount 2.
	transfer(t, "S1", 3, 1, 2, all)
	want = [3]int{want[0] + 2, want[1], want[2] - 2}
	for _, id := range all {
		if got := balances(t, id); got != want {
			t.Fatalf("%s balances %v, want %v on every replica", id, got, want)
		}
	}
	if want != start {
		t.Fatalf("after the loop every client should be back to %v, got %v", start, want)
	}
}

func TestClusterBallotNumbersAgreeAfterRound(t *testing.T) {
	startCluster(t)
	all := []string{"S1", "S2", "S3"}
	transfer(t, "S2", 1, 3, 1, all)
	defer transfer(t, "S2", 3, 1, 1, all) // give the money back
	var leader, follower int
	call(t, "S2", "FetchBallotNumber", struct{}{}, &leader)
	for _, id := range []string{"S1", "S3"} {
		call(t, id, "FetchBallotNumber", struct{}{}, &follower)
		if follower != leader {
			t.Fatalf("%s ballot %d, leader S2 ballot %d", id, follower, leader)
		}
	}
}
