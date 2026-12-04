//go:build gc && (arm64 || (amd64 && !windows))

package eventloop

// tracksHolder is whether Unlocked can tell the goroutine that holds the
// global lock from the others.
const tracksHolder = true

// goroutine identifies the calling goroutine: the address of its runtime
// descriptor, unique among the goroutines that are alive.
func goroutine() uintptr
