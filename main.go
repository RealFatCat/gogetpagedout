package main

import (
	"flag"
	"log"
	"time"

	"github.com/realfatcat/gogetpagedout/pkg/pagedout"
)

var (
	url            = flag.String("url", "https://pagedout.institute/", "set url to get issues from")
	lastIssue      = flag.Int("lastIssue", 0, "last downloaded issue")
	outDir         = flag.String("outdir", "out", "path to output directory")
	timeout        = flag.Duration("httpTimeout", 1*time.Minute, "http timeout")
	maxConcurrency = flag.Int("maxConcurrent", 5, "max concurrent issue downloads")
)

func main() {
	flag.Parse()

	scrp, err := pagedout.NewScraper(*url, *lastIssue, *outDir, *timeout, *maxConcurrency)
	if err != nil {
		log.Fatalf("creating new scraper: %s", err)
	}
	if err := scrp.Scrape(); err != nil {
		log.Fatal(err)
	}
}
