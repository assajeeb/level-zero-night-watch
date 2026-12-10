package session

import (
	"fmt"
	"sync/atomic"
	"testing"
)

// BenchmarkParallelNights: many nights processed concurrently, in order.
func BenchmarkParallelNights(b *testing.B) {
	m := NewManager(nil)
	var nightID atomic.Int64
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		sid := fmt.Sprintf("B-%d", nightID.Add(1))
		m.Handle([]byte(start(sid, 1500, 5, "")))
		seq := 2
		for pb.Next() {
			var r Reply
			if seq%3 == 0 {
				r = m.Handle([]byte(login(sid, seq, seq/10)))
			} else {
				r = m.Handle([]byte(transfer(sid, seq, seq/10, 1, "INTERNAL", "A-2")))
			}
			if r.Status != 200 {
				b.Fatalf("%d %s", r.Status, r.Body)
			}
			seq++
		}
	})
}
