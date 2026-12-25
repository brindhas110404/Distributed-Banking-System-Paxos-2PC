package shared

var serversPerCluster int

func SetServersPerCluster(count int) {
	serversPerCluster = count
}

// GetQuorumSize returns a strict majority of the cluster: 2 of 3, 3 of 4, 3 of 5.
// (The old (n+1)/2 gave only half for even sizes: 2 of 4, which two halves could both reach.)
func GetQuorumSize() int {
	return serversPerCluster/2 + 1
}
