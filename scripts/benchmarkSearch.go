//go:build ignore

// benchmarkSearch measures search.query latency against a running daemon:
// go run scripts/benchmarkSearch.go -runs 200
// Success criterion 3: p95 < 100 ms on a 5,000-file corpus.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/ipc/rpc"
)

var benchmarkQueries = []string{
	"wifi password",
	"loan pre-approval letter",
	"nginx 502 upstream",
	"quarterly budget forecast",
	"flight confirmation hotel",
	"insurance claim warranty",
	"meeting agenda notes",
	"expense travel receipt",
}

func main() {
	runs := flag.Int("runs", 200, "number of queries to run")
	flag.Parse()

	configuration, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load configuration:", err)
		os.Exit(1)
	}
	client := rpc.NewClient(configuration.SocketPath())

	durations := make([]time.Duration, 0, *runs)
	for index := 0; index < *runs; index++ {
		query := benchmarkQueries[index%len(benchmarkQueries)]
		start := time.Now()
		_, err := client.Call(context.Background(), "search.query", map[string]any{"query": query})
		if err != nil {
			fmt.Fprintln(os.Stderr, "search failed:", err)
			os.Exit(1)
		}
		durations = append(durations, time.Since(start))
	}

	sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
	percentile := func(fraction float64) time.Duration {
		index := int(fraction * float64(len(durations)-1))
		return durations[index]
	}
	fmt.Printf("runs: %d\np50: %s\np95: %s\np99: %s\nmax: %s\n",
		len(durations), percentile(0.50), percentile(0.95), percentile(0.99), durations[len(durations)-1])
	if percentile(0.95) > 100*time.Millisecond {
		fmt.Println("FAIL: p95 exceeds the 100 ms budget")
		os.Exit(1)
	}
	fmt.Println("PASS: p95 within the 100 ms budget")
}
