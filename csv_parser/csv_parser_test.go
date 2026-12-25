package csv_parser

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseCSVGroupsTransactionsIntoSets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sets.csv")
	data := `1,"(21, 700, 1)","[S1, S2, S3, S4, S5, S6, S7, S8, S9]","[S1, S4, S7]"
,"(1301, 1302, 3)",,
2,"(301, 1302, 9)","[S1, S3, S4]","[S1, S4, S7]"
,"(501, 502, 3)",,
,"(7, 8, 2)",,
`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	sets, err := ParseCSV(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) != 2 {
		t.Fatalf("got %d sets, want 2", len(sets))
	}
	first, second := sets[0], sets[1]
	if first.SetNumber != 1 || len(first.Transactions) != 2 || len(first.ActiveServerList) != 9 {
		t.Fatalf("set 1 parsed wrong: %+v", first)
	}
	if first.Transactions[0] != (Transaction{Source: 21, Destination: 700, Amount: 1}) {
		t.Fatalf("first transaction = %+v", first.Transactions[0])
	}
	if !reflect.DeepEqual(second.ActiveServerList, []string{"S1", "S3", "S4"}) {
		t.Fatalf("set 2 active servers = %v", second.ActiveServerList)
	}
	if !reflect.DeepEqual(second.ContactServerList, []string{"S1", "S4", "S7"}) {
		t.Fatalf("set 2 contact servers = %v", second.ContactServerList)
	}
	if len(second.Transactions) != 3 || second.Transactions[2].Amount != 2 {
		t.Fatalf("set 2 transactions = %+v", second.Transactions)
	}
}

func TestParseCSVRejectsBadNumbers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.csv")
	os.WriteFile(path, []byte(`1,"(21, x, 1)","[S1]","[S1]"`+"\n"), 0o644)
	if _, err := ParseCSV(path); err == nil {
		t.Fatal("a non-numeric destination should be rejected")
	}
}

func TestParseCSVReadsShippedTestData(t *testing.T) {
	for _, f := range []string{"example.csv", "transactions.csv"} {
		sets, err := ParseCSV(filepath.Join("..", "testdata", f))
		if err != nil || len(sets) == 0 {
			t.Fatalf("%s: %d sets, %v", f, len(sets), err)
		}
		for _, s := range sets {
			if len(s.Transactions) == 0 || len(s.ActiveServerList) == 0 {
				t.Fatalf("%s set %d is incomplete: %+v", f, s.SetNumber, s)
			}
		}
	}
}
