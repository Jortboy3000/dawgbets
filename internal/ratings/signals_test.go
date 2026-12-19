package ratings

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadTop5Dir(t *testing.T) {
	dir := t.TempDir()
	// Older files call the columns MarketID and SelectionID.
	write(t, dir, "a.csv", "Date,Track,Race Name,Race,MarketID,SelectionID,Number,Horse,Rank\n"+
		"1/01/2024,Ascot,R1,1,1.100,11,1,A,1\n1/01/2024,Ascot,R1,1,1.100,12,2,B,2\n")
	write(t, dir, "b.csv", "\ufeffDate,Track,Race Name,Race,Market,Selection,Number,Horse,Rank\n"+
		"2/01/2025,Ascot,R1,1,200,21,1,C,3\n2/01/2025,Ascot,R1,1,200,21,1,C,1\n2/01/2025,Ascot,R1,1,200,22,2,D,\n")
	top, err := LoadTop5Dir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if top.Rank[Key{"100", "11"}] != 1 || top.Rank[Key{"100", "12"}] != 2 {
		t.Errorf("old column names or the 1. prefix not handled: %v", top.Rank)
	}
	if top.Rank[Key{"200", "21"}] != 1 {
		t.Error("a repeated horse should keep its best rank")
	}
	if top.Rows != 5 || top.Skipped != 1 || len(top.Races) != 2 {
		t.Errorf("rows %d skipped %d races %d", top.Rows, top.Skipped, len(top.Races))
	}
}

func TestLoadTipsDir(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "t.csv", "Tipster_Name,MeetingDate,TrackName,Content,International_Meeting,Racing_Code,Race,Selection,BettingStrategy,MarketType,RP,SelectionName,Stake,BestBet,Market_ID,Selection_ID\n"+
		"Terry  Leighton,1/01/2025,Ascot,EXPERT TIPS,FALSE,Thoroughbred,1,4,BACK,WIN,$2.10,4. A,4,BEST BET,237704736,78433881\n"+
		"Someone,1/01/2025,Ascot,LAY OF THE DAY,TRUE,Harness,1,4,LAY,PLACE,,4. B,2,,1.5,6\n"+
		"Nobody,1/01/2025,Ascot,EXPERT TIPS,FALSE,Thoroughbred,1,4,BACK,WIN,,4. C,2,,,\n")
	tips, err := LoadTipsDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(tips) != 2 {
		t.Fatalf("got %d tips, want 2 (the one without ids is skipped)", len(tips))
	}
	a := tips[0]
	if a.Tipster != "Terry Leighton" || !a.Back || !a.Win || !a.BestBet || a.Overseas || a.RP != 2.10 || a.Stake != 4 || a.Key != (Key{"237704736", "78433881"}) {
		t.Errorf("first tip read wrong: %+v", a)
	}
	b := tips[1]
	if b.Back || b.Win || b.BestBet || !b.Overseas || b.RP != 0 || b.Key != (Key{"5", "6"}) {
		t.Errorf("second tip read wrong: %+v", b)
	}
}
