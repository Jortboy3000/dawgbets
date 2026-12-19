package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const dataListing = "https://betfair-datascientists.github.io/data/dataListing/"

var (
	pricePattern = regexp.MustCompile(`^ANZ_Thoroughbreds_\d{4}(_\d{2})?\.(zip|csv)$`)
	kashPattern  = regexp.MustCompile(`^Kash_Model_Results_\d{4}(_\d{2})?\.csv$`)
	top5Pattern  = regexp.MustCompile(`^Top5_Model_Results_\d{4}(_\d{2})?\.csv$`)
	tipsPattern  = regexp.MustCompile(`^Hub_Tipster_Results_\d{4}[-_][0-9-]+\.csv$|^Hub_Tipster_Results_\d{4}\.csv$`)
	hrefPattern  = regexp.MustCompile(`href="([^"]+)"`)
)

// fetch downloads Betfair's free Australian and NZ thoroughbred price files
// (and, with -kash, the Kash model ratings) from the Betfair data site.
// Files already on disk are skipped, except the newest of each kind, which
// Betfair may still be updating.
func fetch(args []string) error {
	fs := flag.NewFlagSet("fetch", flag.ExitOnError)
	listing := fs.String("listing", dataListing, "the Betfair data listing page")
	raw := fs.String("raw", "data/raw", "folder for the price files")
	kashDir := fs.String("kash-dir", "data/kash", "folder for the Kash ratings")
	withKash := fs.Bool("kash", false, "also download the Kash model ratings (about 125 MB)")
	top5Dir := fs.String("top5-dir", "data/top5", "folder for the Top 5 model ratings")
	withTop5 := fs.Bool("top5", false, "also download the Top 5 model ratings")
	tipsDir := fs.String("tipsters-dir", "data/tipsters", "folder for the Hub tipster results")
	withTips := fs.Bool("tipsters", false, "also download the Hub tipster results")
	force := fs.Bool("force", false, "download every file again")
	fs.Parse(args)

	client := &http.Client{Timeout: 10 * time.Minute}
	page, err := get(client, *listing)
	if err != nil {
		return fmt.Errorf("reading the listing page: %w", err)
	}
	prices, kash, err := findFiles(*listing, string(page))
	if err != nil {
		return err
	}
	if len(prices) == 0 {
		return fmt.Errorf("no price files found on %s: has the page changed?", *listing)
	}
	fmt.Printf("found %d price files and %d Kash files on the Betfair data page\n", len(prices), len(kash))

	if err := download(client, prices, *raw, *force); err != nil {
		return err
	}
	if *withKash {
		if err := download(client, kash, *kashDir, *force); err != nil {
			return err
		}
	}
	for _, extra := range []struct {
		want    bool
		pattern *regexp.Regexp
		dir     string
		what    string
	}{{*withTop5, top5Pattern, *top5Dir, "Top 5"}, {*withTips, tipsPattern, *tipsDir, "tipster"}} {
		if !extra.want {
			continue
		}
		files, err := findMatching(*listing, string(page), extra.pattern)
		if err != nil {
			return err
		}
		fmt.Printf("found %d %s files\n", len(files), extra.what)
		if err := download(client, files, extra.dir, *force); err != nil {
			return err
		}
	}
	return nil
}

// findMatching picks the links whose file name matches pattern, as full
// addresses sorted by file name.
func findMatching(base, page string, pattern *regexp.Regexp) ([]string, error) {
	b, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range hrefPattern.FindAllStringSubmatch(page, -1) {
		ref, err := url.Parse(m[1])
		if err != nil {
			continue
		}
		full := b.ResolveReference(ref).String()
		if !seen[full] && pattern.MatchString(path.Base(ref.Path)) {
			seen[full] = true
			out = append(out, full)
		}
	}
	sort.Slice(out, func(i, j int) bool { return path.Base(out[i]) < path.Base(out[j]) })
	return out, nil
}

// findFiles picks the price and Kash file links out of the listing page and
// turns them into full addresses, sorted by file name.
func findFiles(base, page string) (prices, kash []string, err error) {
	b, err := url.Parse(base)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for _, m := range hrefPattern.FindAllStringSubmatch(page, -1) {
		ref, err := url.Parse(m[1])
		if err != nil {
			continue
		}
		full := b.ResolveReference(ref).String()
		name := path.Base(ref.Path)
		if seen[full] {
			continue
		}
		switch {
		case pricePattern.MatchString(name):
			prices = append(prices, full)
		case kashPattern.MatchString(name):
			kash = append(kash, full)
		default:
			continue
		}
		seen[full] = true
	}
	byName := func(list []string) {
		sort.Slice(list, func(i, j int) bool { return path.Base(list[i]) < path.Base(list[j]) })
	}
	byName(prices)
	byName(kash)
	return prices, kash, nil
}

func download(client *http.Client, urls []string, dir string, force bool) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	got, skipped := 0, 0
	for i, u := range urls {
		name := path.Base(u)
		dest := filepath.Join(dir, name)
		newest := i == len(urls)-1
		if _, err := os.Stat(dest); err == nil && !force && !newest {
			skipped++
			continue
		}
		fmt.Printf("  downloading %s ... ", name)
		data, err := get(client, u)
		if err != nil {
			fmt.Println("failed")
			return fmt.Errorf("%s: %w", name, err)
		}
		// Write to a temporary name first so a broken download never
		// leaves a half-written file behind.
		tmp := dest + ".part"
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, dest); err != nil {
			return err
		}
		fmt.Printf("%.1f MB\n", float64(len(data))/1e6)
		got++
	}
	fmt.Printf("%s: %d downloaded, %d already there\n", dir, got, skipped)
	return nil
}

func get(client *http.Client, u string) ([]byte, error) {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		resp, err := client.Get(u)
		if err == nil {
			data, rerr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK && rerr == nil {
				return data, nil
			}
			if rerr != nil {
				err = rerr
			} else {
				err = fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			if resp.StatusCode >= 400 && resp.StatusCode < 500 {
				return nil, err // retrying won't help
			}
		}
		lastErr = err
		time.Sleep(time.Duration(attempt*2) * time.Second)
	}
	return nil, fmt.Errorf("after 3 tries: %w", lastErr)
}

// isPrice reports whether a file name is one of the price files; used by tests.
func isPrice(name string) bool { return pricePattern.MatchString(strings.TrimSpace(name)) }
