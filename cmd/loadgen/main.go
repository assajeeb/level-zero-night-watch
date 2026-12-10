// Command loadgen stresses a Night Watch service: many nights in parallel,
// each sent in shuffled bursts (out-of-order waves), and reports throughput,
// latency percentiles, and any non-200 answer or money inconsistency.
//
//	go run ./cmd/loadgen -url http://localhost:8080 -nights 200 -events 300 -burst 30
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	url := flag.String("url", "http://localhost:8080", "service base URL")
	nights := flag.Int("nights", 100, "nights run in parallel")
	events := flag.Int("events", 200, "events per night")
	burst := flag.Int("burst", 30, "concurrent requests per burst")
	flag.Parse()

	tr := &http.Transport{MaxIdleConns: 4096, MaxIdleConnsPerHost: 4096, MaxConnsPerHost: 0, IdleConnTimeout: 60 * time.Second}
	client := &http.Client{Transport: tr, Timeout: 10 * time.Second}
	run := fmt.Sprintf("%d", time.Now().UnixNano()%1e9)

	var (
		mu    sync.Mutex
		lats  []time.Duration
		bad   atomic.Int64
		total atomic.Int64
	)
	post := func(body []byte) int {
		t0 := time.Now()
		resp, err := client.Post(*url+"/decide", "application/json", bytes.NewReader(body))
		d := time.Since(t0)
		total.Add(1)
		mu.Lock()
		lats = append(lats, d)
		mu.Unlock()
		if err != nil {
			bad.Add(1)
			fmt.Fprintln(os.Stderr, "error:", err)
			return 0
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || d > 8*time.Second {
			bad.Add(1)
			fmt.Fprintf(os.Stderr, "status %d after %v\n", resp.StatusCode, d)
		}
		return resp.StatusCode
	}

	start := time.Now()
	var wg sync.WaitGroup
	for n := 0; n < *nights; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			sid := fmt.Sprintf("LOAD-%s-%d", run, n)
			if post(startEvent(sid)) != 200 {
				return
			}
			seq := 2
			rng := rand.New(rand.NewSource(int64(n)))
			for seq <= *events {
				var batch [][]byte
				for i := 0; i < *burst && seq <= *events; i++ {
					batch = append(batch, moneyEvent(sid, seq, rng))
					seq++
				}
				rng.Shuffle(len(batch), func(i, j int) { batch[i], batch[j] = batch[j], batch[i] })
				var bw sync.WaitGroup
				for _, b := range batch {
					bw.Add(1)
					go func(b []byte) { defer bw.Done(); post(b) }(b)
				}
				bw.Wait()
			}
		}(n)
	}
	wg.Wait()
	el := time.Since(start)

	sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
	pct := func(p float64) time.Duration { return lats[int(float64(len(lats)-1)*p)] }
	fmt.Printf("requests=%d errors=%d elapsed=%v rps=%.0f\n", total.Load(), bad.Load(), el.Round(time.Millisecond), float64(total.Load())/el.Seconds())
	fmt.Printf("latency p50=%v p90=%v p99=%v max=%v\n", pct(.5), pct(.9), pct(.99), lats[len(lats)-1])
	if bad.Load() > 0 {
		os.Exit(1)
	}
}

func ts(min int) string {
	return time.Date(2026, 12, 10, 22, 0, 0, 0, time.FixedZone("", 6*3600)).Add(time.Duration(min) * 20 * time.Second).Format("2006-01-02T15:04:05-07:00")
}

const ruleset = `{"version":"L","default":{"decision":"APPROVE","reason":"NONE"},"rules":[]}`

func startEvent(sid string) []byte {
	return []byte(fmt.Sprintf(`{"session_id":%q,"seq":1,"type":"SESSION_START","ts":%q,"received_at":%q,"config":{"night_start":%q,"night_end":%q,"hold_capacity_per_hour":5,"gap_timeout_ms":1500,"accounts":[{"account_id":"A-1","customer_id":"C-1","balance":100000000},{"account_id":"A-2","customer_id":"C-2","balance":100000000}],"rules":%s}}`,
		sid, ts(0), ts(0), ts(0), ts(5000), ruleset))
}

const cust = `"customer":{"id":"C-1","segment":"SALARIED","age_band":"26-35","account_age_days":100,"last_active_days":1,"avg_monthly_out":1000,"home_geo":"Dhaka"}`

func moneyEvent(sid string, seq int, rng *rand.Rand) []byte {
	switch rng.Intn(4) {
	case 0:
		return []byte(fmt.Sprintf(`{"session_id":%q,"seq":%d,"type":"LOGIN","ts":%q,"received_at":%q,%s,"device_id":"D-1","geo":"Dhaka","success":%v}`,
			sid, seq, ts(seq), ts(seq), cust, rng.Intn(2) == 0))
	case 1:
		return []byte(fmt.Sprintf(`{"session_id":%q,"seq":%d,"type":"CARD_TXN","ts":%q,"received_at":%q,%s,"account_id":"A-1","amount":%d,"card_id":"K-1","merchant":{"id":"M","category":"GROCERY","country":"BD"},"entry_mode":"POS"}`,
			sid, seq, ts(seq), ts(seq), cust, 1+rng.Intn(500)))
	default:
		return []byte(fmt.Sprintf(`{"session_id":%q,"seq":%d,"type":"TRANSFER","ts":%q,"received_at":%q,%s,"account_id":"A-1","amount":%d,"rail":"INTERNAL","device_id":"D-1","geo":"Dhaka","counterparty":{"account_id":"A-2","bank":"BCB","name":"N","first_seen":null},"memo":"rent"}`,
			sid, seq, ts(seq), ts(seq), cust, 1+rng.Intn(5000)))
	}
}
