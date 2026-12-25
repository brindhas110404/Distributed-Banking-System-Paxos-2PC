package database

import (
	"os"
	"testing"
)

// openTemp creates a server database inside a temporary folder.
func openTemp(t *testing.T, serverID string, clients []int) *Database {
	t.Helper()
	dir := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
	db, err := InitDatabase(serverID, clients)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.DB.Close() })
	return db
}

func TestNewClientsStartWithTenAndUnlocked(t *testing.T) {
	db := openTemp(t, "S1", []int{1, 2, 3})
	for _, id := range []int{1, 2, 3} {
		bal, err := GetClientBalance(db.DB, id)
		if err != nil || bal != 10 {
			t.Fatalf("client %d balance %d, %v; want 10", id, bal, err)
		}
		if locked, _ := IsLocked(db.DB, id); locked {
			t.Fatalf("client %d should start unlocked", id)
		}
	}
	if _, err := GetClientBalance(db.DB, 99); err == nil {
		t.Fatal("unknown client should be an error")
	}
}

func TestReopeningKeepsBalances(t *testing.T) {
	db := openTemp(t, "S2", []int{1})
	UpdateClientBalance(db.DB, 1, -4)
	db.DB.Close()
	again, err := InitDatabase("S2", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	defer again.DB.Close()
	if bal, _ := GetClientBalance(again.DB, 1); bal != 6 {
		t.Fatalf("after reopen balance %d, want 6 (restart must not reset money)", bal)
	}
}

func TestLocks(t *testing.T) {
	db := openTemp(t, "S1", []int{5})
	SetLock(db.DB, 5)
	if locked, _ := IsLocked(db.DB, 5); !locked {
		t.Fatal("client should be locked")
	}
	UnsetLock(db.DB, 5)
	if locked, _ := IsLocked(db.DB, 5); locked {
		t.Fatal("client should be unlocked")
	}
}

func TestTransactionsAreStoredOnce(t *testing.T) {
	db := openTemp(t, "S1", []int{1, 2})
	if err := AddTransaction(db.DB, "tx1", 1, 2, 3, 4, 1, "committed"); err != nil {
		t.Fatal(err)
	}
	if err := AddTransaction(db.DB, "tx1", 1, 2, 3, 4, 1, "committed"); err == nil {
		t.Fatal("the same transaction ID must not be stored twice")
	}
	tx, err := GetTransaction(db.DB, "tx1")
	if err != nil || tx.Source != 1 || tx.Destination != 2 || tx.Amount != 3 || tx.BallotNumber != 4 {
		t.Fatalf("read back %+v, %v", tx, err)
	}
	if _, err := GetTransaction(db.DB, "missing"); err == nil {
		t.Fatal("missing transaction should be an error")
	}
	all, _ := GetAllTransactions(db.DB)
	if len(all) != 1 {
		t.Fatalf("%d transactions stored, want 1", len(all))
	}
	ClearTransactions(db.DB)
	if all, _ := GetAllTransactions(db.DB); len(all) != 0 {
		t.Fatal("clear should remove every transaction")
	}
}
