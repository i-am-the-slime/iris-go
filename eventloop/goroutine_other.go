//go:build !gc || !(arm64 || (amd64 && !windows))

package eventloop

// tracksHolder is false where Go offers no cheap way to identify a
// goroutine: there, a blocking call keeps the global lock.
const tracksHolder = false

func goroutine() uintptr { return 0 }
