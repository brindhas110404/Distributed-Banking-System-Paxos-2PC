package server

import (
	"distributed-banking/database"
	"distributed-banking/shared"
	"os"
	"testing"
)

// newServer builds a server with its own database in a temporary folder,
// without starting the RPC listener.
func newServer(t *testing.T, id string, clients []int) *Server {
	t.Helper()
	dir := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
	db, err := database.InitDatabase(id, clients)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.DB.Close() })
	return &Server{ID: id, ClusterID: "C1", Database: db}
}

func balance(t *testing.T, s *Server, client int) int {
	t.Helper()
	b, err := database.GetClientBalance(s.Database.DB, client)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func locked(t *testing.T, s *Server, client int) bool {
	t.Helper()
	l, err := database.IsLocked(s.Database.DB, client)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestTransferMovesMoneyAndReleasesLocks(t *testing.T) {
	s := newServer(t, "S1", []int{1, 2})
	tx := shared.Transaction{TransactionID: "t1", Source: 1, Destination: 2, Amount: 4}
	if err := s.CheckAndLockClients(tx); err != nil {
		t.Fatal(err)
	}
	if !locked(t, s, 1) || !locked(t, s, 2) {
		t.Fatal("both clients should be locked while the transfer is in flight")
	}
	if err := s.CommitTransactionInDB(tx); err != nil {
		t.Fatal(err)
	}
	if balance(t, s, 1) != 6 || balance(t, s, 2) != 14 {
		t.Fatalf("balances %d/%d, want 6/14", balance(t, s, 1), balance(t, s, 2))
	}
	if locked(t, s, 1) || locked(t, s, 2) {
		t.Fatal("locks should be released after commit")
	}
}

func TestTransferRejectedWithoutEnoughMoney(t *testing.T) {
	s := newServer(t, "S1", []int{1, 2})
	err := s.CheckAndLockClients(shared.Transaction{Source: 1, Destination: 2, Amount: 11})
	if err == nil {
		t.Fatal("a transfer larger than the balance must be rejected")
	}
	if locked(t, s, 1) || locked(t, s, 2) {
		t.Fatal("a rejected transfer must not leave locks behind")
	}
}

func TestTransferRejectedWhileClientLocked(t *testing.T) {
	s := newServer(t, "S1", []int{1, 2, 3})
	database.SetLock(s.Database.DB, 2)
	if err := s.CheckAndLockClients(shared.Transaction{Source: 1, Destination: 2, Amount: 1}); err == nil {
		t.Fatal("a locked receiver must block the transfer")
	}
	if err := s.CheckAndLockClients(shared.Transaction{Source: 2, Destination: 3, Amount: 1}); err == nil {
		t.Fatal("a locked sender must block the transfer")
	}
}

func TestCatchUpAppliesMissedTransfersOnlyOnce(t *testing.T) {
	// A server that was down missed two committed transfers. Catching up must
	// apply each missed transfer exactly once. A later, longer history repeats
	// the first two and adds one more: only the new one may move money (this is
	// the double-applied commit bug found during recovery testing).
	s := newServer(t, "S3", []int{1, 2, 3})
	a := shared.Transaction{TransactionID: "a", Source: 1, Destination: 2, Amount: 3, Status: "committed"}
	b := shared.Transaction{TransactionID: "b", Source: 2, Destination: 3, Amount: 5, Status: "committed"}
	c := shared.Transaction{TransactionID: "c", Source: 3, Destination: 1, Amount: 2, Status: "committed"}

	steps := []struct {
		history []shared.Transaction
		want    [3]int
	}{
		{[]shared.Transaction{a, b}, [3]int{7, 8, 15}},
		{[]shared.Transaction{a, b}, [3]int{7, 8, 15}},    // same history again: no change
		{[]shared.Transaction{a, b, c}, [3]int{9, 8, 13}}, // only c is new
	}
	for i, step := range steps {
		if err := s.UpdateCommittedTransactionsInDB(step.history); err != nil {
			t.Fatal(err)
		}
		got := [3]int{balance(t, s, 1), balance(t, s, 2), balance(t, s, 3)}
		if got != step.want {
			t.Fatalf("step %d balances %v, want %v", i+1, got, step.want)
		}
	}
	all, _ := database.GetAllTransactions(s.Database.DB)
	if len(all) != 3 {
		t.Fatalf("%d transactions stored, want 3", len(all))
	}
}

func TestCatchUpSkipsPendingCrossShardEntries(t *testing.T) {
	s := newServer(t, "S2", []int{1, 2})
	history := []shared.Transaction{{TransactionID: "p", Source: 1, Destination: 2, Amount: 4, Status: "P"}}
	if err := s.UpdateCommittedTransactionsInDB(history); err != nil {
		t.Fatal(err)
	}
	if balance(t, s, 1) != 10 || balance(t, s, 2) != 10 {
		t.Fatal("a pending (status P) entry must not move money during catch-up")
	}
}

func TestTwoPhaseCommitAbortRollsBackSource(t *testing.T) {
	s := newServer(t, "S1", []int{1})
	tx := shared.Transaction{TransactionID: "x", Source: 1, Destination: 1500, Amount: 4, Status: "P"}
	// Prepared side of a cross-shard transfer: money taken, sender locked.
	database.AddTransaction(s.Database.DB, tx.TransactionID, tx.Source, tx.Destination, tx.Amount, 1, 1, "P")
	database.UpdateClientBalance(s.Database.DB, 1, -4)
	database.SetLock(s.Database.DB, 1)

	var reply shared.TwoPCReply
	if err := s.Handle2PCCommit(shared.TwoPCArgs{Transaction: tx, Role: "2PCabort", CrossShardRole: "source"}, &reply); err != nil {
		t.Fatal(err)
	}
	if balance(t, s, 1) != 10 {
		t.Fatalf("abort should give the money back: balance %d, want 10", balance(t, s, 1))
	}
	if locked(t, s, 1) {
		t.Fatal("abort should release the sender lock")
	}
}

func TestTwoPhaseCommitKeepsMoneyAndRecordsCommit(t *testing.T) {
	s := newServer(t, "S4", []int{1500})
	tx := shared.Transaction{TransactionID: "y", Source: 1, Destination: 1500, Amount: 4, Status: "P"}
	database.AddTransaction(s.Database.DB, tx.TransactionID, tx.Source, tx.Destination, tx.Amount, 1, 4, "P")
	database.UpdateClientBalance(s.Database.DB, 1500, 4)
	database.SetLock(s.Database.DB, 1500)

	var reply shared.TwoPCReply
	if err := s.Handle2PCCommit(shared.TwoPCArgs{Transaction: tx, Role: "2PCcommit", CrossShardRole: "destination"}, &reply); err != nil {
		t.Fatal(err)
	}
	if balance(t, s, 1500) != 14 || locked(t, s, 1500) {
		t.Fatal("commit should keep the credit and release the lock")
	}
	if c, err := database.GetTransaction(s.Database.DB, "y-C"); err != nil || c.Status != "C" {
		t.Fatalf("commit record missing: %+v, %v", c, err)
	}
}
