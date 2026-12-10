package aff

// A fiber runs on a goroutine of its own, and a program forks many short ones:
// a parallel traversal forks a fiber per element. Starting a goroutine for each
// costs the start and then the growth of its stack, copied each time it
// doubles, to the depth of the fiber's code. A goroutine whose fiber finished
// therefore waits in a pool for the next fiber to run, with its stack as it
// grew; the collector shrinks a stack that stays mostly unused.

// idleWorkers holds the goroutines waiting for a fiber. A goroutine only
// waits there while nothing else needs it, so the pool's size bounds how many
// stay alive between bursts of fibers.
var idleWorkers = make(chan *worker, 256)

type worker struct {
	next chan *fiber
}

// runOnWorker runs the fiber's main on an idle goroutine, or a new one.
func runOnWorker(f *fiber) {
	select {
	case w := <-idleWorkers:
		w.next <- f
	default:
		w := &worker{next: make(chan *fiber, 1)}
		go w.run(f)
	}
}

// run runs fibers one after another: after one has handed the lock back, the
// goroutine offers itself for the next, or ends when the pool is full.
func (w *worker) run(f *fiber) {
	for {
		f.main()
		select {
		case idleWorkers <- w:
			f = <-w.next
		default:
			return
		}
	}
}
