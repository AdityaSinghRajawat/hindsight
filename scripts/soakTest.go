//go:build ignore

// soakTest churns a watched folder (create/modify/delete) against a running
// daemon and samples its memory, asserting the RSS budget holds:
//
//	go run scripts/soakTest.go -dir /tmp/hs-soak-watch -duration 5m
//
// The release gate runs it for 24h; short runs catch leaks early.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/ipc/rpc"
)

const memoryBudgetMegabytes = 120

func main() {
	directory := flag.String("dir", "", "watched folder to churn (must already be indexed)")
	duration := flag.Duration("duration", 5*time.Minute, "how long to churn")
	flag.Parse()
	if *directory == "" {
		fmt.Fprintln(os.Stderr, "usage: soakTest -dir <watched folder> [-duration 24h]")
		os.Exit(1)
	}

	configuration, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load configuration:", err)
		os.Exit(1)
	}
	client := rpc.NewClient(configuration.SocketPath())

	random := rand.New(rand.NewSource(time.Now().UnixNano()))
	deadline := time.Now().Add(*duration)
	iteration := 0
	peakMemory := int64(0)

	for time.Now().Before(deadline) {
		iteration++
		name := filepath.Join(*directory, fmt.Sprintf("soak_%03d.txt", iteration%200))
		switch iteration % 3 {
		case 0:
			os.Remove(name)
		default:
			content := fmt.Sprintf("soak iteration %d randomness %d churned content", iteration, random.Int63())
			os.WriteFile(name, []byte(content), 0644)
		}

		if iteration%20 == 0 {
			memory, queueDepth, err := sampleStatus(client)
			if err != nil {
				fmt.Fprintln(os.Stderr, "status sample failed:", err)
				os.Exit(1)
			}
			peakMemory = max(peakMemory, memory)
			fmt.Printf("iteration %d: mem %d MB (peak %d), queue %d\n", iteration, memory, peakMemory, queueDepth)
			if memory > memoryBudgetMegabytes {
				fmt.Printf("FAIL: RSS %d MB exceeds the %d MB budget\n", memory, memoryBudgetMegabytes)
				os.Exit(1)
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	fmt.Printf("PASS: %d iterations, peak memory %d MB (budget %d MB)\n", iteration, peakMemory, memoryBudgetMegabytes)
}

func sampleStatus(client *rpc.Client) (int64, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	data, err := client.Call(ctx, "system.status", struct{}{})
	if err != nil {
		return 0, 0, err
	}
	var status struct {
		MemMb      int64 `json:"memMb"`
		QueueDepth int   `json:"queueDepth"`
	}
	if err := json.Unmarshal(data, &status); err != nil {
		return 0, 0, err
	}
	return status.MemMb, status.QueueDepth, nil
}
