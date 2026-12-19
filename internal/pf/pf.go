// Package pf reads Punting Form's API (v2): the meetings on a day, and the
// results of each meeting. It is written from Punting Form's published
// documentation (docs.puntingform.com.au); field names it isn't sure of are
// read under every likely name.
//
// The API key is a secret: it goes in the address of every request, so this
// package never prints addresses or saves them.
package pf

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// BaseURL is Punting Form's API address. Tests change it.
const BaseURL = "https://api.puntingform.com.au"

// Client calls the API.
type Client struct {
	Key   string
	Base  string
	HTTP  *http.Client
	Retry time.Duration // wait before the first retry; doubles each time
}

// New makes a client for Punting Form's real API.
func New(key string) *Client {
	return &Client{Key: key, Base: BaseURL, HTTP: &http.Client{Timeout: 60 * time.Second}, Retry: 5 * time.Second}
}

// ErrDenied means the key was refused or the subscription doesn't cover the
// request. Retrying won't help.
var ErrDenied = errors.New("Punting Form refused the request: check PF_API_KEY and that the subscription includes the API")

// Get fetches path with the query values plus the API key and returns the
// raw reply. It retries up to 3 times on server errors and rate limits,
// waiting longer each time, and checks the reply's own status.
func (c *Client) Get(path string, q url.Values) ([]byte, error) {
	q2 := url.Values{}
	for k, v := range q {
		q2[k] = v
	}
	q2.Set("apiKey", c.Key)
	addr := c.Base + path + "?" + q2.Encode()
	wait := c.Retry
	var last error
	for try := 0; try < 4; try++ {
		if try > 0 {
			time.Sleep(wait)
			wait *= 2
		}
		req, err := http.NewRequest("GET", addr, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		resp, err := c.HTTP.Do(req)
		if err != nil {
			// The error text can contain the address, and so the key.
			last = fmt.Errorf("%s: network error", path)
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
		resp.Body.Close()
		switch {
		case err != nil:
			last = fmt.Errorf("%s: reading reply: %v", path, err)
			continue
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			return nil, ErrDenied
		case resp.StatusCode == 429 || resp.StatusCode >= 500:
			last = fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
			continue
		case resp.StatusCode != 200:
			return nil, fmt.Errorf("%s: HTTP %d: %s", path, resp.StatusCode, snippet(body))
		}
		var env struct {
			StatusCode int    `json:"statusCode"`
			Error      string `json:"error"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return nil, fmt.Errorf("%s: reply isn't JSON: %s", path, snippet(body))
		}
		if env.StatusCode == 401 || env.StatusCode == 403 {
			return nil, ErrDenied
		}
		if env.Error != "" || env.StatusCode >= 400 {
			return nil, fmt.Errorf("%s: Punting Form says: %d %s", path, env.StatusCode, env.Error)
		}
		return body, nil
	}
	return nil, last
}

func snippet(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

// MeetingsList fetches the meetings on one day (YYYY-MM-DD).
func (c *Client) MeetingsList(date string) ([]byte, error) {
	return c.Get("/v2/form/meetingslist", url.Values{"meetingDate": {date}})
}

// Results fetches the results of every race at a meeting.
func (c *Client) Results(meetingID int) ([]byte, error) {
	return c.Get("/v2/form/results", url.Values{"meetingId": {strconv.Itoa(meetingID)}, "raceNumber": {"0"}})
}

// Flex reads a value Punting Form may send as a number or a string
// ("1200", "1200m", 1200).
type Flex string

func (f *Flex) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = Flex(strings.TrimSpace(v))
		return nil
	}
	*f = Flex(s)
	return nil
}

// Int reads the leading digits: "1200m" gives 1200, "" gives 0.
func (f Flex) Int() int {
	s := string(f)
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

// Track is a racetrack as the meetings list describes it.
type Track struct {
	Name     string `json:"name"`
	TrackID  int    `json:"trackId"`
	Location string `json:"location"` // M city, P provincial, C country
	State    string `json:"state"`
	Country  string `json:"country"`
	Abbrev   string `json:"abbrev"`
	Surface  string `json:"surface"`
}

// Meeting is one entry in the meetings list.
type Meeting struct {
	MeetingID      int    `json:"meetingId"`
	MeetingDate    string `json:"meetingDate"`
	Track          Track  `json:"track"`
	TabMeeting     bool   `json:"tabMeeting"`
	RailPosition   string `json:"railPosition"`
	IsBarrierTrial bool   `json:"isBarrierTrial"`
	IsJumps        bool   `json:"isJumps"`
}

// ParseMeetings reads a meetings-list reply.
func ParseMeetings(body []byte) ([]Meeting, error) {
	var r struct {
		PayLoad []Meeting `json:"payLoad"`
	}
	err := json.Unmarshal(body, &r)
	return r.PayLoad, err
}

// Australian reports whether a meeting is in Australia or New Zealand, the
// countries in Betfair's files.
func (m Meeting) Australian() bool {
	switch strings.ToUpper(strings.TrimSpace(m.Track.Country)) {
	case "AU", "AUS", "AUSTRALIA", "NZ", "NZL", "NEW ZEALAND":
		return true
	case "":
		return m.Track.State != "" // Australian tracks have a state
	}
	return false
}

// Runner is one runner's result.
type Runner struct {
	Position        int     `json:"position"`
	Margin          float64 `json:"margin"`
	TabNo           int     `json:"tabNo"`
	Name            string  `json:"runner"`
	RunnerID        int     `json:"runnerId"`
	Trainer         string  `json:"trainer"`
	TrainerID       int     `json:"trainerId"`
	Jockey          string  `json:"jockey"`
	JockeyID        int     `json:"jockeyId"`
	Barrier         int     `json:"barrier"`
	OriginalBarrier int     `json:"originalBarrier"`
	Weight          float64 `json:"weight"`
	JockeyClaim     float64 `json:"jockeyClaim"`
	InRun           string  `json:"inRun"`
	Flucs           string  `json:"flucs"`
	Price           float64 `json:"price"` // official starting price
	GearChanges     string  `json:"gearChanges"`
	StewardsReports string  `json:"stewardsReports"`
	FormID          int     `json:"formId"`
}

// Race is one race's result.
type Race struct {
	RaceID               int      `json:"raceId"`
	RaceNumber           int      `json:"raceNumber"`
	TrackConditionLabel  string   `json:"trackConditionLabel"`
	TrackConditionNumber int      `json:"trackConditionNumber"`
	OfficialRaceTime     string   `json:"officialRaceTimeString"`
	SectionalDistance    int      `json:"sectionalDistance"`
	OfficialSectional    float64  `json:"officialSectionalTime"`
	WindDirection        int      `json:"windDirection"`
	WindSpeed            float64  `json:"windSpeed"`
	WeightType           string   `json:"weightType"`
	LimitWeight          float64  `json:"limitWeight"`
	Distance             Flex     `json:"distance"`
	Class                string   `json:"class"`
	RaceClass            string   `json:"raceClass"` // the form data's name for it
	Runners              []Runner `json:"runners"`
}

// ClassName is the race's class under whichever name it came.
func (r Race) ClassName() string {
	if r.Class != "" {
		return r.Class
	}
	return r.RaceClass
}

// Results is one meeting's results.
type Results struct {
	MeetingID   int    `json:"meetingId"`
	Track       string `json:"track"`
	TrackID     int    `json:"trackId"`
	MeetingDate string `json:"meetingDate"`
	Races       []Race `json:"raceResults"`
}

// ParseResults reads a results reply.
func ParseResults(body []byte) ([]Results, error) {
	var r struct {
		PayLoad []Results `json:"payLoad"`
	}
	err := json.Unmarshal(body, &r)
	return r.PayLoad, err
}

// Day returns the YYYY-MM-DD part of a Punting Form date such as
// "2021-03-06T00:00:00".
func Day(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// Saved is everything dawg pf download saved: each meeting's results, and
// the state of each meeting's track (NZ for New Zealand) from the meetings
// lists.
type Saved struct {
	Meetings []Results
	State    map[int]string // by meeting id
}

// LoadDir reads the meetings/ and results/ folders under dir.
func LoadDir(dir string) (Saved, error) {
	s := Saved{State: map[int]string{}}
	lists, _ := filepath.Glob(filepath.Join(dir, "meetings", "*.json"))
	for _, name := range lists {
		body, err := os.ReadFile(name)
		if err != nil {
			return s, err
		}
		ms, err := ParseMeetings(body)
		if err != nil {
			return s, fmt.Errorf("%s: %v", name, err)
		}
		for _, m := range ms {
			st := m.Track.State
			if st == "" && strings.HasPrefix(strings.ToUpper(m.Track.Country), "N") {
				st = "NZ"
			}
			s.State[m.MeetingID] = st
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "results", "*.json"))
	sort.Strings(files)
	for _, name := range files {
		body, err := os.ReadFile(name)
		if err != nil {
			return s, err
		}
		res, err := ParseResults(body)
		if err != nil {
			return s, fmt.Errorf("%s: %v", name, err)
		}
		s.Meetings = append(s.Meetings, res...)
	}
	return s, nil
}

// Name makes a horse name comparable between Punting Form and Betfair:
// capitals and digits only, with any "(NZ)" style suffix dropped.
func Name(s string) string {
	if i := strings.Index(s, "("); i > 0 {
		s = s[:i]
	}
	var b strings.Builder
	for _, c := range strings.ToUpper(s) {
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		}
	}
	return b.String()
}
