package shared

import (
	"reflect"
	"testing"
)

func TestServerAddresses(t *testing.T) {
	cases := map[string]string{"S1": "localhost:5001", "S9": "localhost:5009", "S12": "localhost:5012"}
	for id, want := range cases {
		got, err := ServerAddresses(id)
		if err != nil || got != want {
			t.Fatalf("ServerAddresses(%q) = %q, %v; want %q", id, got, err, want)
		}
	}
	for _, bad := range []string{"", "S", "X1", "Sabc", "s1"} {
		if _, err := ServerAddresses(bad); err == nil {
			t.Fatalf("ServerAddresses(%q) should fail", bad)
		}
	}
}

func TestQuorumIsMajorityOfCluster(t *testing.T) {
	for servers, want := range map[int]int{1: 1, 3: 2, 4: 3, 5: 3, 6: 4} {
		SetServersPerCluster(servers)
		if got := GetQuorumSize(); got != want {
			t.Fatalf("cluster of %d: quorum %d, want %d", servers, got, want)
		}
	}
}

func TestContactServerForCluster(t *testing.T) {
	contacts := []string{"S1", "S4", "S7"}
	for cluster, want := range map[string]string{"C1": "S1", "C2": "S4", "C3": "S7"} {
		got, err := GetContactServerForCluster(cluster, contacts)
		if err != nil || got != want {
			t.Fatalf("%s: got %q, %v; want %q", cluster, got, err, want)
		}
	}
	for _, bad := range []string{"C0", "C4", "1", "Cx"} {
		if _, err := GetContactServerForCluster(bad, contacts); err == nil {
			t.Fatalf("%q should be rejected", bad)
		}
	}
}

func TestClusterMappingAndFilter(t *testing.T) {
	ServerToClusterMapping = map[string]string{}
	InitializeServerToClusterMapping(map[string][]string{
		"C1": {"S1", "S2", "S3"},
		"C2": {"S4", "S5", "S6"},
	})
	if c, err := GetClusterID("S5"); err != nil || c != "C2" {
		t.Fatalf("S5 -> %q, %v; want C2", c, err)
	}
	if _, err := GetClusterID("S99"); err == nil {
		t.Fatal("unknown server should be an error")
	}
	got := FilterActiveServers([]string{"S1", "S3", "S4", "S6"}, "C1")
	if !reflect.DeepEqual(got, []string{"S1", "S3"}) {
		t.Fatalf("active servers in C1 = %v", got)
	}
}

func TestTransactionQueueOrder(t *testing.T) {
	var q TransactionQueue
	if !q.IsEmpty() || q.Dequeue() != nil {
		t.Fatal("new queue should be empty")
	}
	q.Enqueue(Transaction{TransactionID: "a"})
	q.Enqueue(Transaction{TransactionID: "b"})
	q.EnqueueFront(Transaction{TransactionID: "retry"})
	if q.Length() != 3 {
		t.Fatalf("length %d, want 3", q.Length())
	}
	for _, want := range []string{"retry", "a", "b"} {
		if got := q.Dequeue(); got == nil || got.TransactionID != want {
			t.Fatalf("dequeued %v, want %s", got, want)
		}
	}
	if !q.IsEmpty() {
		t.Fatal("queue should be empty after draining")
	}
}
