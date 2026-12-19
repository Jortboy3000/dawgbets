package logbook

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRead(t *testing.T) {
	dir := t.TempDir()
	day1 := `{"kind":"catalogue","at":"2026-12-20T03:00:00Z","market":{"marketId":"1.1","marketStartTime":"2026-12-20T04:00:00Z","event":{"venue":"Randwick"},"runners":[{"selectionId":5,"runnerName":"1. Alpha","metadata":{"STALL_DRAW":"3"}}]}}
{"kind":"prices","at":"2026-12-20T03:00:05Z","mark":60,"book":{"marketId":"1.1","runners":[{"selectionId":5,"lastPriceTraded":5}]}}
{"kind":"prices","at":"2026-12-20T03:00:30Z","mark":60,"book":{"marketId":"1.1","runners":[{"selectionId":5,"lastPriceTraded":9}]}}
{"kind":"prices","at":"2026-12-20T03:00:05Z","mark":60,"book":{"marketId":"9.9"}}
{"kind":"catalogue","at":"2026-12-20T03:50:00Z","market":{"marketId":"1.1","marketStartTime":"2026-12-20T04:00:00Z","event":{"venue":"Randwick"},"runners":[{"selectionId":5,"runnerName":"1. Alpha","metadata":{"STALL_DRAW":"3","JOCKEY_NAME":"New Rider"}}]}}
{"kind":"catalogue","at":"2026-12-20T01:00:00Z","market":{"marketId":"1.0","marketStartTime":"2026-12-20T02:00:00Z","event":{"venue":"Rosehill"}}}
{"kind":"result","at":"2026-12-20T04:20:00Z","book":{"marketId":"1.1","status":"CLOSED","runners":[{"selectionId":5,"status":"WINNER","sp":{"actualSP":4.2}}]}}
{"kind":"prices","at":"2026-12-20T03:59:`
	if err := os.WriteFile(filepath.Join(dir, "2026-12-20.jsonl"), []byte(day1), 0o644); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not a collect file"), 0o644)

	races, rep, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Files != 1 || rep.Records != 7 || rep.BadLines != 1 || rep.Repeats != 1 || rep.Orphans != 1 {
		t.Errorf("report: %+v", rep)
	}
	if len(races) != 2 || races[0].Market.MarketID != "1.0" {
		t.Fatalf("races should be in start order: %+v", races)
	}
	r := races[1]
	if r.Market.Runners[0].Metadata["JOCKEY_NAME"] != "New Rider" {
		t.Error("the later catalogue should replace the earlier one")
	}
	snap := r.Prices[60]
	if got := Runner(&snap.Book, 5); got == nil || got.LastPriceTraded != 5 {
		t.Errorf("the first price record for a mark should be kept: %+v", got)
	}
	if rb := Runner(r.Result, 5); rb == nil || rb.Status != "WINNER" || rb.SP.ActualSP != 4.2 {
		t.Errorf("result: %+v", r.Result)
	}
	if Runner(races[0].Result, 5) != nil {
		t.Error("a race without a result should give no runner")
	}
}
