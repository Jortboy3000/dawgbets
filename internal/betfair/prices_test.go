package betfair

import (
	"strings"
	"testing"
)

const header = "LOCAL_MEETING_DATE,SCHEDULED_RACE_TIME,ACTUAL_OFF_TIME,TRACK,STATE_CODE,RACE_NO,WIN_MARKET_ID,WIN_MARKET_NAME,PLACE_MARKET_ID,RACING_TYPE,DISTANCE,RACE_TYPE,SELECTION_ID,TAB_NUMBER,SELECTION_NAME,WIN_RESULT,WIN_BSP,PLACE_RESULT,PLACE_BSP,WIN_BSP_VOLUME,WIN_PREPLAY_MAX_PRICE_TAKEN,WIN_PREPLAY_MIN_PRICE_TAKEN,WIN_PREPLAY_LAST_PRICE_TAKEN,WIN_PREPLAY_WEIGHTED_AVERAGE_PRICE_TAKEN,WIN_PREPLAY_VOLUME,WIN_INPLAY_MAX_PRICE_TAKEN,WIN_INPLAY_MIN_PRICE_TAKEN,WIN_LAST_PRICE_TAKEN,WIN_INPLAY_WEIGHTED_AVERAGE_PRICE_TAKEN,WIN_INPLAY_VOLUME,PLACE_BSP_VOLUME,PLACE_MAX_PRICE_TAKEN,PLACE_MIN_PRICE_TAKEN,PLACE_LAST_PRICE_TAKEN,PLACE_WEIGHTED_AVERAGE_PRICE_TAKEN,PLACE_PREPLAY_VOLUME,BEST_AVAIL_BACK_AT_SCHEDULED_OFF,BEST_AVAIL_LAY_AT_SCHEDULED_OFF,BACK_MARKET_PERCENTAGE_AT_SCHEDULED_OFF,LAY_MARKET_PERCENTAGE_AT_SCHEDULED_OFF\n"

// A real row from May 2023, and the same race written the April 2025 way.
const rowISO = "2023-05-01,12:30:00.000,12:30:18.000,Bairnsdale,VIC,1,213514731,R1 1000m Mdn,213514732,Thoroughbred,1000,Mdn,36841438,1,Angerstein,LOSER,42.8,LOSER,6.2,287.46,70,30,65,39.49,497.21,980,34,980,68.98,35.51,454.98,6.2,5,6.2,5.45,156.24,42,46,1.02,0.99\n"
const rowAU = "1/05/2023,12:30:00 PM,12:30:18 PM,Bairnsdale,VIC,1,213514731,R1 1000m Mdn,213514732,Thoroughbred,1000,Mdn,36841438,1,Angerstein,WINNER,42.8,LOSER,6.2,287.46,70,30,65,39.49,497.21,980,34,980,68.98,35.51,454.98,6.2,5,6.2,5.45,156.24,42,46,1.02,0.99\n"

func TestReadCSV(t *testing.T) {
	// Byte-order mark at the start, like the 2023 files.
	rs, err := ReadCSV(strings.NewReader("\ufeff" + header + rowISO + rowAU))
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 {
		t.Fatalf("got %d runners, want 2", len(rs))
	}
	a, b := rs[0], rs[1]
	if a.Date != "2023-05-01" || a.RaceTime != "12:30" || a.Track != "Bairnsdale" || a.BSP != 42.8 || a.Won || a.Placed || a.InMin != 34 || a.InMax != 980 {
		t.Fatalf("ISO row read wrongly: %+v", a)
	}
	if b.Date != "2023-05-01" || b.RaceTime != "12:30" || !b.Won || b.BackAtOff != 42 {
		t.Fatalf("D/MM/YYYY row read wrongly: %+v", b)
	}
}

func TestNormTimePM(t *testing.T) {
	got, err := normTime("2:37:00 PM")
	if err != nil || got != "14:37" {
		t.Fatalf("got %q %v, want 14:37", got, err)
	}
}

func TestUnknownDateFails(t *testing.T) {
	if _, err := normDate("May 1st"); err == nil {
		t.Fatal("expected an error for an unknown date format")
	}
}
