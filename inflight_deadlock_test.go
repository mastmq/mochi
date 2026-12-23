package mqtt

import (
	"sync"
	"testing"
	"time"

	"github.com/mastmq/mochi/v2/packets"
)

// TestInflightNextImmediateRecursiveRLock is the regression test for the
// same recursive read lock as TestClientsGetByListenerRecursiveRLock, in
// Inflight rather than Clients.
//
// NextImmediate takes RLock and then calls GetAll, which takes RLock again.
// sync.RWMutex documents that a reader arriving after a writer is blocked
// waits for that writer, so if a Set or Delete lands between the two
// acquisitions the second RLock waits for the writer, the writer waits for
// the first RLock to be released, and neither ever moves. The server calls
// NextImmediate when a client's send quota is exhausted, while the client's
// own acknowledgements are deleting from the same map.
//
// The window is a handful of instructions wide, so this drives it rather than
// trying to hit it exactly, and fails on a deadline because the goroutine
// that hangs never returns to report anything.
func TestInflightNextImmediateRecursiveRLock(t *testing.T) {
	const (
		iterations = 100000
		deadline   = 20 * time.Second
	)

	i := NewInflights()
	i.Set(packets.Packet{PacketID: 1, Expiry: -1})

	done := make(chan struct{})

	go func() {
		defer close(done)

		var wg sync.WaitGroup
		wg.Add(2)

		// The reader: the server takes this path when the send quota is
		// exhausted and it looks for the next message to release.
		go func() {
			defer wg.Done()
			for n := 0; n < iterations; n++ {
				i.NextImmediate()
			}
		}()

		// The writer: a PUBACK or PUBCOMP deletes from the same map, and a
		// new outbound QoS 1 or 2 publish sets into it.
		go func() {
			defer wg.Done()
			for n := 0; n < iterations; n++ {
				i.Set(packets.Packet{PacketID: 2, Expiry: -1})
				i.Delete(2)
			}
		}()

		wg.Wait()
	}()

	select {
	case <-done:
	case <-time.After(deadline):
		t.Fatalf("deadlocked: NextImmediate and Set/Delete made no progress in %s, "+
			"which is the recursive RLock in NextImmediate", deadline)
	}
}
