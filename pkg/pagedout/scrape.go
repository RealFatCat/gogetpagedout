package pagedout

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	defaultHTTPTimeout    = 1 * time.Minute
	defaultMaxConcurrency = 5

	aKey         = "href"
	downloadSign = "download/PagedOut"

	dirPerm  = 0o755
	filePerm = 0o644
)

type Scraper struct {
	url            string
	lastIssue      int
	outDir         string
	httpTimeout    time.Duration
	maxConcurrency int
}

// NewScraper creates a new scraper instance for downloading issues.
// url is the base URL to scrape from.
// lastIssue is the last issue number already downloaded (0 or negative to download all).
// outDir is the output directory path, must be non-empty.
// httpTimeout sets http timeouts to each request made, if <=0 used default timeout (1 minute).
// maxConcurrency is a max number of concurrent http requests made on downloading issues, if <=0  used default (5).
func NewScraper(url string, lastIssue int, outDir string, httpTimeout time.Duration, maxConcurrency int) (*Scraper, error) {
	if err := validateURL(url); err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}
	if len(outDir) == 0 {
		return nil, fmt.Errorf("output directory must be set")
	}

	if httpTimeout <= 0 {
		httpTimeout = defaultHTTPTimeout
	}
	if maxConcurrency <= 0 {
		maxConcurrency = defaultMaxConcurrency
	}
	return &Scraper{
		url:            url,
		lastIssue:      lastIssue,
		outDir:         outDir,
		httpTimeout:    httpTimeout,
		maxConcurrency: maxConcurrency,
	}, nil
}

func validateURL(u string) error {
	if _, err := url.Parse(u); err != nil {
		return err
	}
	return nil
}

// Scrape downloads the issues from the scraper's URL.
func (s Scraper) Scrape() error {
	doc, err := s.getDoc()
	if err != nil {
		return fmt.Errorf("http request: %w", err)
	}
	issuesLinks := getIssuesLinks(doc, s.lastIssue)

	var wg sync.WaitGroup
	var mu sync.Mutex

	sem := make(chan struct{}, s.maxConcurrency)

	var cErrors error
	for link, idx := range issuesLinks {
		link, idx := link, idx
		wg.Go(func() {
			sem <- struct{}{}        // acquire
			defer func() { <-sem }() // release

			if err := s.getIssue(s.url, link, idx); err != nil {
				mu.Lock()
				cErrors = errors.Join(cErrors, fmt.Errorf("issue %d (%q): %w", idx, link, err))
				mu.Unlock()
			}
		})
	}
	wg.Wait()

	return cErrors
}

func (s Scraper) getIssue(u string, link string, idx int) error {
	issueFullURL, err := url.JoinPath(u, link)
	if err != nil {
		return fmt.Errorf("joining path for %q and %q: %w", u, link, err)
	}

	body, err := httpGetBody(issueFullURL, s.httpTimeout)
	if err != nil {
		return fmt.Errorf("downloading issue file %q: %w", issueFullURL, err)
	}

	dirName := strconv.Itoa(idx)
	writeTo := filepath.Join(s.outDir, dirName)

	if err := os.MkdirAll(writeTo, dirPerm); err != nil {
		return fmt.Errorf("creating output dir for %q: %w", issueFullURL, err)
	}

	split := strings.Split(link, "/")

	fileName := split[len(split)-1]
	if len(fileName) == 0 {
		return fmt.Errorf("output filename has zero length, %q", fileName)
	}

	if err := os.WriteFile(filepath.Join(writeTo, fileName), body, filePerm); err != nil {
		return fmt.Errorf("writing response to file for issue %q: %w", issueFullURL, err)
	}
	return nil
}

func (s Scraper) getDoc() (*html.Node, error) {
	body, err := httpGetBody(s.url, s.httpTimeout)
	if err != nil {
		return nil, fmt.Errorf("fetching document from %q: %w", s.url, err)
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("parsing HTML from %q: %w", s.url, err)
	}
	return doc, nil
}

func httpGetBody(url string, timeout time.Duration) ([]byte, error) {
	client := &http.Client{
		Timeout: timeout,
	}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code %d for %q", resp.StatusCode, url)
	}
	return io.ReadAll(resp.Body)
}

func getIssuesLinks(doc *html.Node, lastIssue int) map[string]int {
	res := make(map[string]int)

	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.DataAtom == atom.A {
			for _, a := range n.Attr {
				if a.Key == aKey && strings.Contains(a.Val, downloadSign) {
					idx, err := parseIdx(a.Val)
					if err != nil {
						log.Print(err)
						continue
					}

					if idx <= lastIssue {
						continue
					}

					res[a.Val] = idx
					break
				}
			}
		}
	}

	return res
}

func parseIdx(s string) (int, error) {
	re := regexp.MustCompile(`.*PagedOut_(\d+).*`)
	matches := re.FindStringSubmatch(s)
	if len(matches) < 2 {
		return 0, fmt.Errorf("failed parse index of issue file %q", s)
	}
	return strconv.Atoi(matches[1])
}
