package bfapi

import (
	"strings"
	"time"
)

// Catalogue describes one market: what it is, when it starts and who runs.
// Racing runners carry "metadata": barrier (STALL_DRAW), jockey
// (JOCKEY_NAME), trainer (TRAINER_NAME), weight (WEIGHT_VALUE), recent form
// (FORM) and more. Which keys are filled in varies by country.
type Catalogue struct {
	MarketID     string    `json:"marketId"`
	MarketName   string    `json:"marketName"`
	StartTime    time.Time `json:"marketStartTime"`
	TotalMatched float64   `json:"totalMatched"`
	Description  struct {
		MarketType string `json:"marketType"`
		RaceType   string `json:"raceType"`
	} `json:"description"`
	Event struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		CountryCode string `json:"countryCode"`
		Venue       string `json:"venue"`
		Timezone    string `json:"timezone"`
	} `json:"event"`
	Runners []RunnerInfo `json:"runners"`
}

// RunnerInfo is one runner in a Catalogue.
type RunnerInfo struct {
	SelectionID  int64             `json:"selectionId"`
	RunnerName   string            `json:"runnerName"`
	SortPriority int               `json:"sortPriority"`
	Metadata     map[string]string `json:"metadata"`
}

// Name is the horse's name without the "3. " saddlecloth prefix Betfair puts
// on Australian runner names.
func (r RunnerInfo) Name() string {
	n := strings.TrimSpace(r.RunnerName)
	if i := strings.Index(n, ". "); i > 0 && i <= 3 && isDigits(n[:i]) {
		n = n[i+2:]
	}
	return n
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

// Book is a market's prices and state at one moment.
type Book struct {
	MarketID      string       `json:"marketId"`
	IsDataDelayed bool         `json:"isMarketDataDelayed"`
	Status        string       `json:"status"` // OPEN, SUSPENDED, CLOSED
	InPlay        bool         `json:"inplay"`
	TotalMatched  float64      `json:"totalMatched"`
	Runners       []RunnerBook `json:"runners"`
}

// RunnerBook is one runner in a Book.
type RunnerBook struct {
	SelectionID     int64   `json:"selectionId"`
	Status          string  `json:"status"` // ACTIVE, REMOVED, WINNER, LOSER, PLACED
	LastPriceTraded float64 `json:"lastPriceTraded"`
	TotalMatched    float64 `json:"totalMatched"`
	SP              struct {
		NearPrice float64 `json:"nearPrice"`
		FarPrice  float64 `json:"farPrice"`
		ActualSP  float64 `json:"actualSP"`
	} `json:"sp"`
	Ex struct {
		Back []PriceSize `json:"availableToBack"`
		Lay  []PriceSize `json:"availableToLay"`
	} `json:"ex"`
}

// PriceSize is a price and the money available at it.
type PriceSize struct {
	Price float64 `json:"price"`
	Size  float64 `json:"size"`
}

// RaceFilter picks win markets for Australian horse races starting between
// from and to, at the given venues (all venues if none are given).
func RaceFilter(from, to time.Time, venues []string) map[string]any {
	f := map[string]any{
		"eventTypeIds":    []string{"7"}, // horse racing
		"marketCountries": []string{"AU"},
		"marketTypeCodes": []string{"WIN"},
		"marketStartTime": map[string]string{"from": from.UTC().Format(time.RFC3339), "to": to.UTC().Format(time.RFC3339)},
	}
	if len(venues) > 0 {
		f["venues"] = venues
	}
	return f
}

// Catalogues lists the markets matching filter, with runner details.
// Betfair limits how much one request may ask for, so keep max at 100 or
// fewer when asking for runner details.
func (c *Client) Catalogues(filter map[string]any, max int) ([]Catalogue, error) {
	var out []Catalogue
	err := c.Call("listMarketCatalogue", map[string]any{
		"filter":           filter,
		"marketProjection": []string{"EVENT", "MARKET_START_TIME", "MARKET_DESCRIPTION", "RUNNER_DESCRIPTION", "RUNNER_METADATA"},
		"sort":             "FIRST_TO_START",
		"maxResults":       max,
	}, &out)
	return out, err
}

// BooksPerCall is how many markets one Books call may ask for. Betfair
// weighs each request (best offers 5, projected SP 3, traded SP 7 per market)
// and refuses anything over 200 with TOO_MUCH_DATA.
const BooksPerCall = 10

// Books reads prices for up to BooksPerCall markets: the best 3 back and lay
// prices, the last traded price, and the starting price once known.
func (c *Client) Books(marketIDs []string) ([]Book, error) {
	var out []Book
	err := c.Call("listMarketBook", map[string]any{
		"marketIds": marketIDs,
		"priceProjection": map[string]any{
			"priceData": []string{"EX_BEST_OFFERS", "SP_AVAILABLE", "SP_TRADED"},
		},
	}, &out)
	return out, err
}
