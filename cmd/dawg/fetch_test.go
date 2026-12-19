package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

const samplePage = `
<a href="../assets/ANZ_Thoroughbreds_2025.zip">Aus &amp; NZ Thoroughbreds 2025</a>
<a href="../assets/ANZ_Thoroughbreds_2026_01.csv">2026-01</a>
<a href="../assets/ANZ_Thoroughbreds_2026_02.csv">2026-02</a>
<a href="../assets/ANZ_Thoroughbreds_2026_02.csv">again</a>
<a href="../assets/ANZ_Greyhounds_2026_01.csv">dogs</a>
<a href="../assets/AFL_2025_Match_Odds.csv">AFL</a>
<a href="../assets/Kash_Model_Results_2025.csv">Kash 2025</a>
<a href="../assets/UK_IE_Thoroughbred_Racing_Model_2025.csv">UK</a>
`

func TestFindFiles(t *testing.T) {
	prices, kash, err := findFiles("https://example.com/data/dataListing/", samplePage)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"https://example.com/data/assets/ANZ_Thoroughbreds_2025.zip",
		"https://example.com/data/assets/ANZ_Thoroughbreds_2026_01.csv",
		"https://example.com/data/assets/ANZ_Thoroughbreds_2026_02.csv",
	}
	if fmt.Sprint(prices) != fmt.Sprint(want) {
		t.Fatalf("prices:\n got %v\nwant %v", prices, want)
	}
	if len(kash) != 1 || kash[0] != "https://example.com/data/assets/Kash_Model_Results_2025.csv" {
		t.Fatalf("kash: %v", kash)
	}
	if isPrice("ANZ_Greyhounds_2026_01.csv") {
		t.Fatal("greyhound file taken as a price file")
	}
}

// A fake Betfair site: check files download once, and that a second run
// skips them except the newest one.
func TestFetchDownloadsAndSkips(t *testing.T) {
	var hits int64
	mux := http.NewServeMux()
	mux.HandleFunc("/data/dataListing/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, samplePage)
	})
	mux.HandleFunc("/data/assets/", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&hits, 1)
		fmt.Fprint(w, "contents of "+filepath.Base(r.URL.Path))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	raw := filepath.Join(dir, "raw")
	args := []string{"-listing", srv.URL + "/data/dataListing/", "-raw", raw, "-kash-dir", filepath.Join(dir, "kash")}

	if err := fetch(args); err != nil {
		t.Fatal(err)
	}
	if hits != 3 {
		t.Fatalf("first run downloaded %d files, want 3", hits)
	}
	data, err := os.ReadFile(filepath.Join(raw, "ANZ_Thoroughbreds_2026_01.csv"))
	if err != nil || string(data) != "contents of ANZ_Thoroughbreds_2026_01.csv" {
		t.Fatalf("file contents %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "kash")); !os.IsNotExist(err) {
		t.Fatal("Kash files should only download with -kash")
	}

	hits = 0
	if err := fetch(args); err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("second run downloaded %d files, want 1 (only the newest)", hits)
	}

	hits = 0
	if err := fetch(append(args, "-kash")); err != nil {
		t.Fatal(err)
	}
	if hits != 2 { // newest price file again, plus the Kash file
		t.Fatalf("run with -kash downloaded %d files, want 2", hits)
	}
}

func TestFindMatching(t *testing.T) {
	page := `<a href="../assets/Top5_Model_Results_2025.csv">x</a>
<a href="../assets/Top5_Model_Results_2026_01.csv">x</a>
<a href="../assets/Hub_Tipster_Results_2024_05-12.csv">x</a>
<a href="../assets/Hub_Tipster_Results_2025.csv">x</a>
<a href="../assets/Hub_Tipster_Results_2026-01.csv">x</a>
<a href="../assets/Kash_Model_Results_2025.csv">x</a>`
	top5, _ := findMatching("https://example.com/data/dataListing/", page, top5Pattern)
	tips, _ := findMatching("https://example.com/data/dataListing/", page, tipsPattern)
	if len(top5) != 2 || top5[0] != "https://example.com/data/assets/Top5_Model_Results_2025.csv" {
		t.Errorf("top5: %v", top5)
	}
	if len(tips) != 3 {
		t.Errorf("tipsters: %v", tips)
	}
}
