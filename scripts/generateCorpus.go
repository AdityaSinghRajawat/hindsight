//go:build ignore

// generateCorpus writes a deterministic synthetic text corpus for search
// benchmarks: go run scripts/generateCorpus.go -dir /tmp/corpus -count 5000
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
)

var vocabulary = strings.Fields(`
	invoice receipt statement contract lease mortgage approval letter bank
	router password network wireless sticker photo screenshot error nginx
	upstream timeout gateway server deploy release notes meeting agenda
	quarterly report budget forecast expense travel flight confirmation
	hotel booking reference policy handbook onboarding checklist diagram
	architecture pipeline queue index search latency benchmark measurement
	kitchen recipe ingredients garden appointment insurance claim warranty
	license registration renewal certificate transcript syllabus schedule`)

var markerDocuments = map[string]string{
	"marker_wifi.txt":     "Network: HomeNet_5G Pass: hunter2-wifi-password on the router sticker",
	"marker_mortgage.txt": "Your loan pre-approval letter from Meridian Bank is enclosed",
	"marker_nginx.txt":    "nginx 502 bad gateway upstream timed out while reading response header",
}

func main() {
	directory := flag.String("dir", "", "output directory (required)")
	count := flag.Int("count", 5000, "number of files to generate")
	flag.Parse()
	if *directory == "" {
		fmt.Fprintln(os.Stderr, "usage: generateCorpus -dir <path> [-count N]")
		os.Exit(1)
	}
	if err := os.MkdirAll(*directory, 0755); err != nil {
		fmt.Fprintln(os.Stderr, "create corpus directory:", err)
		os.Exit(1)
	}

	random := rand.New(rand.NewSource(42)) // fixed seed: identical corpus every run
	for index := 0; index < *count; index++ {
		var builder strings.Builder
		paragraphs := 2 + random.Intn(6)
		for paragraph := 0; paragraph < paragraphs; paragraph++ {
			words := 30 + random.Intn(90)
			for word := 0; word < words; word++ {
				builder.WriteString(vocabulary[random.Intn(len(vocabulary))])
				builder.WriteByte(' ')
			}
			builder.WriteString("\n\n")
		}
		name := fmt.Sprintf("document_%05d.txt", index)
		if err := os.WriteFile(filepath.Join(*directory, name), []byte(builder.String()), 0644); err != nil {
			fmt.Fprintln(os.Stderr, "write corpus file:", err)
			os.Exit(1)
		}
	}
	for name, content := range markerDocuments {
		if err := os.WriteFile(filepath.Join(*directory, name), []byte(content), 0644); err != nil {
			fmt.Fprintln(os.Stderr, "write marker file:", err)
			os.Exit(1)
		}
	}
	fmt.Printf("wrote %d files (plus %d markers) to %s\n", *count, len(markerDocuments), *directory)
}
