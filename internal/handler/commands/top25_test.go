package commands

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/comms"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
	"github.com/pyrousnet/pyrous-gobot/internal/users"
)

func TestTop25SendsProgressBeforeFetching(t *testing.T) {
	responseCh := make(chan comms.Response, 2)
	userData, err := json.Marshal(users.User{Id: "user-id", Name: "test"})
	if err != nil {
		t.Fatal(err)
	}
	c := cache.GetLocalCache()
	c.Put(users.KeyPrefix+"test", userData)
	event := BotCommand{
		sender:          "@test",
		cache:           c,
		ReplyChannel:    &platform.Channel{ID: "channel-id"},
		ResponseChannel: responseCh,
	}

	fetcher := func(*http.Client, cache.Cache) ([]apTop25Rank, string, error) {
		progress := <-responseCh
		if progress.Message != "I'm pulling the latest AP Top 25 now—please wait a moment." {
			t.Fatalf("unexpected progress message: %q", progress.Message)
		}
		return []apTop25Rank{{Rank: 1, TeamName: "Alpha"}}, "Week 4", nil
	}

	if err := event.top25WithFetcher(event, fetcher); err != nil {
		t.Fatalf("Top25 returned error: %v", err)
	}
	final := <-responseCh
	if final.Message != "### AP Top 25 (Week 4)\n| Rank | Team | Record | Movement |\n| ---: | --- | :---: | :---: |\n| 1 | Alpha | 0-0-0 | — |\n\nSource: [AP News — AP Top 25 Poll]("+apTop25URL+")" {
		t.Fatalf("unexpected final response: %q", final.Message)
	}
}

func TestFetchAPTop25(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hub/ap-top-25-college-football-poll":
			io.WriteString(w, `<bsp-top-poll-results-module data-top25-poll-id="poll-123" data-week="Week 2" data-api-base-url="`+"http://"+r.Host+`"></bsp-top-poll-results-module>`)
		case "/top25PollResult":
			if r.URL.Query().Get("top25PollId") != "poll-123" || r.URL.Query().Get("week") != "Week 2" {
				t.Errorf("unexpected query: %s", r.URL.RawQuery)
			}
			io.WriteString(w, `{"week":"Week 2","ranks":[{"rank":2,"teamName":"Beta","win":8,"loss":4,"tie":0},{"rank":1,"teamName":"Alpha","win":10,"loss":2,"tie":1}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	teams, week, err := fetchAPTop25FromURL(server.Client(), server.URL+"/hub/ap-top-25-college-football-poll")
	if err != nil {
		t.Fatalf("fetchAPTop25FromURL() error = %v", err)
	}
	if week != "Week 2" || len(teams) != 2 {
		t.Fatalf("week = %q, teams = %#v", week, teams)
	}
	if teams[0].Rank != 1 || teams[0].TeamName != "Alpha" || formatAPRecord(teams[0]) != "10-2-1" {
		t.Fatalf("teams were not sorted by rank: %#v", teams)
	}
}

func TestFetchCachedAPTop25AvoidsRepeatedLookup(t *testing.T) {
	requests := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path == "/hub/ap-top-25-college-football-poll" {
			io.WriteString(w, `<bsp-top-poll-results-module data-top25-poll-id="poll-123" data-week="Week 2" data-api-base-url="`+server.URL+`"></bsp-top-poll-results-module>`)
			return
		}
		io.WriteString(w, `{"week":"Week 2","ranks":[{"rank":1,"teamName":"Alpha"}]}`)
	}))
	defer server.Close()

	c := cache.GetLocalCache()
	fetcher := func(client *http.Client) ([]apTop25Rank, string, error) {
		return fetchAPTop25FromURL(client, server.URL+"/hub/ap-top-25-college-football-poll")
	}
	if _, _, err := fetchCachedAPTop25WithFetcher(server.Client(), c, fetcher); err != nil {
		t.Fatalf("first fetch error = %v", err)
	}
	firstRequestCount := requests
	if _, _, err := fetchCachedAPTop25WithFetcher(server.Client(), c, fetcher); err != nil {
		t.Fatalf("cached fetch error = %v", err)
	}
	if requests != firstRequestCount {
		t.Fatalf("cached fetch made %d additional HTTP requests", requests-firstRequestCount)
	}
}

func TestFetchAPTop25FallsBackWhenCurrentPollIsUnavailable(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hub/ap-top-25-college-football-poll" {
			io.WriteString(w, `<bsp-top-poll-results-module data-top25-poll-id="poll-123" data-week="Week 2" data-api-base-url="`+server.URL+`"></bsp-top-poll-results-module><option value="Week 1" data-close-at="1">Week 1</option>`)
			return
		}
		if r.URL.Query().Get("week") == "Week 2" {
			http.Error(w, `{"message":"Result not available for this week"}`, http.StatusBadRequest)
			return
		}
		io.WriteString(w, `{"week":"Week 1","ranks":[{"rank":1,"teamName":"Alpha"}]}`)
	}))
	defer server.Close()

	teams, week, err := fetchAPTop25FromURL(server.Client(), server.URL+"/hub/ap-top-25-college-football-poll")
	if err != nil {
		t.Fatalf("fetchAPTop25FromURL() error = %v", err)
	}
	if week != "Week 1" || len(teams) != 1 || teams[0].TeamName != "Alpha" {
		t.Fatalf("fallback result = week %q, teams %#v", week, teams)
	}
}

func TestFetchAPTop25Fallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("top25PollId") != "poll-123" || r.URL.Query().Get("week") != "Week 1" {
			t.Fatalf("unexpected query: %s", r.URL.RawQuery)
		}
		io.WriteString(w, `{"week":"Week 1","ranks":[{"rank":1,"teamName":"Alpha"}]}`)
	}))
	defer server.Close()

	teams, week, available, err := fetchAPTop25Week(server.Client(), server.URL, "poll-123", "Week 1", "https://apnews.com/hub/ap-top-25-college-football-poll")
	if err != nil || !available || week != "Week 1" || len(teams) != 1 {
		t.Fatalf("fallback API result = teams %#v, week %q, available %t, err %v", teams, week, available, err)
	}
}

func TestAPTop25FallbackWeeks(t *testing.T) {
	weeks := apWeeksForNCAAFWeek(3)
	want := []string{"Week 2", "Week 1", "Preseason"}
	if strings.Join(weeks, ",") != strings.Join(want, ",") {
		t.Fatalf("fallback weeks = %v, want %v", weeks, want)
	}
}

func TestFetchCurrentNCAAFWeek(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("dates") != "20260914" {
			t.Fatalf("unexpected dates query: %s", r.URL.RawQuery)
		}
		io.WriteString(w, `{"events":[{"week":{"number":3}}]}`)
	}))
	defer server.Close()

	week, err := fetchCurrentNCAAFWeekFromURL(server.Client(), time.Date(2026, time.September, 14, 12, 0, 0, 0, time.UTC), server.URL)
	if err != nil || week != 3 {
		t.Fatalf("current week = %d, error = %v", week, err)
	}
}

func TestFetchCurrentNCAAFWeekRetriesTransientBadRequest(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("dates") != "20260914" {
			t.Fatalf("unexpected dates query: %s", r.URL.RawQuery)
		}
		requests++
		if requests == 1 {
			http.Error(w, "temporary ESPN failure", http.StatusBadRequest)
			return
		}
		io.WriteString(w, `{"events":[{"week":{"number":4}}]}`)
	}))
	defer server.Close()

	week, err := fetchCurrentNCAAFWeekFromURL(server.Client(), time.Date(2026, time.September, 14, 12, 0, 0, 0, time.UTC), server.URL)
	if err != nil || week != 4 {
		t.Fatalf("current week = %d, error = %v", week, err)
	}
	if requests != 2 {
		t.Fatalf("request count = %d, want 2", requests)
	}
}

func TestFetchCurrentNCAAFWeekChecksEachDay(t *testing.T) {
	var dates []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dates = append(dates, r.URL.Query().Get("dates"))
		switch r.URL.Query().Get("dates") {
		case "20260914", "20260915":
			io.WriteString(w, `{"events":[]}`)
		case "20260916":
			io.WriteString(w, `{"events":[{"week":{"number":4}}]}`)
		default:
			t.Errorf("unexpected dates query: %s", r.URL.Query().Get("dates"))
			io.WriteString(w, `{"events":[]}`)
		}
	}))
	defer server.Close()

	week, err := fetchCurrentNCAAFWeekFromURL(server.Client(), time.Date(2026, time.September, 14, 12, 0, 0, 0, time.UTC), server.URL)
	if err != nil || week != 4 {
		t.Fatalf("current week = %d, error = %v", week, err)
	}
	if strings.Join(dates, ",") != "20260914,20260915,20260916" {
		t.Fatalf("dates queried = %v, want the first three individual dates", dates)
	}
}

func TestFetchCurrentNCAAFWeekChecksLateDays(t *testing.T) {
	var dates []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		date := r.URL.Query().Get("dates")
		dates = append(dates, date)
		if date == "20260920" {
			io.WriteString(w, `{"events":[{"week":{"number":4}}]}`)
			return
		}
		io.WriteString(w, `{"events":[]}`)
	}))
	defer server.Close()

	week, err := fetchCurrentNCAAFWeekFromURL(server.Client(), time.Date(2026, time.September, 14, 12, 0, 0, 0, time.UTC), server.URL)
	if err != nil || week != 4 {
		t.Fatalf("current week = %d, error = %v", week, err)
	}
	if strings.Join(dates, ",") != "20260914,20260915,20260916,20260917,20260918,20260919,20260920" {
		t.Fatalf("dates queried = %v, want all seven individual dates", dates)
	}
}

func TestFetchCurrentNCAAFWeekIncludesResponseDetails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream diagnostic", http.StatusBadRequest)
	}))
	defer server.Close()

	_, _, err := fetchNCAAFWeekDate(server.Client(), server.URL, time.Date(2026, time.September, 14, 0, 0, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), "upstream diagnostic") {
		t.Fatalf("error = %v, want upstream response details", err)
	}
}

func TestFormatAPTop25(t *testing.T) {
	message := formatAPTop25([]apTop25Rank{{Rank: 1, Trend: 2, TeamName: "Alpha", Wins: 10, Losses: 2, Ties: 1}, {Rank: 25, Trend: -3, TeamName: "Beta", Wins: 8, Losses: 4}, {Rank: 12, TeamName: "Gamma", Wins: 6, Losses: 6}}, "Week 2")
	want := []string{
		"### AP Top 25 (Week 2)",
		"| Rank | Team | Record | Movement |",
		"| ---: | --- | :---: | :---: |",
		"| 1 | Alpha | 10-2-1 | 🟢 ▲ 2 |",
		"| 25 | Beta | 8-4-0 | 🔴 ▼ 3 |",
		"| 12 | Gamma | 6-6-0 | — |",
		"Source: [AP News — AP Top 25 Poll](" + apTop25URL + ")",
	}
	for _, line := range want {
		if !strings.Contains(message, line) {
			t.Errorf("formatted message missing %q:\n%s", line, message)
		}
	}
}

func TestFetchCFPRankingsFromURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/rankings":
			if r.URL.Query().Get("poll") != "cfp" || r.URL.Query().Get("year") != "2026" {
				t.Errorf("unexpected rankings request: %s", r.URL.String())
			}
			io.WriteString(w, `[{"season":2026,"seasonType":"regular","week":9,"polls":[{"poll":"Playoff Committee Rankings","ranks":[{"rank":3,"teamId":2390,"school":"Miami"},{"rank":1,"teamId":61,"school":"Georgia"}]}]},{"season":2026,"seasonType":"regular","week":10,"polls":[{"poll":"Playoff Committee Rankings","isFinal":false,"ranks":[{"rank":1,"teamId":2390,"school":"Miami","conference":"ACC","firstPlaceVotes":0,"points":0},{"rank":2,"teamId":61,"school":"Georgia","conference":"SEC","firstPlaceVotes":0,"points":0}]}]}]`)
		case "/records":
			if r.URL.Query().Get("year") != "2026" {
				t.Errorf("unexpected records request: %s", r.URL.String())
			}
			io.WriteString(w, `[{"year":2026,"teamId":2390,"team":"Miami","total":{"games":8,"wins":8,"losses":0,"ties":0}},{"year":2026,"teamId":61,"team":"Georgia","total":{"games":8,"wins":7,"losses":1,"ties":0}}]`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	teams, week, err := fetchCFPRankingsFromURL(server.Client(), server.URL, "test-key", 2026)
	if err != nil {
		t.Fatalf("fetchCFPRankingsFromURL() error = %v", err)
	}
	if week != "Week 10" || len(teams) != 2 || teams[0].Rank != 1 || teams[0].TeamName != "Miami" || formatCFPRecord(teams[0]) != "8-0-0" || teams[0].Movement != 2 || teams[1].Movement != -1 {
		t.Fatalf("rankings = %#v, week = %q", teams, week)
	}
}

func TestFetchCachedCFPRankingsUsesCacheUntilWeeklyRelease(t *testing.T) {
	c := cache.GetLocalCache()
	fetches := 0
	fetcher := func(*http.Client, string, int) ([]cfpRank, string, error) {
		fetches++
		return []cfpRank{{Rank: 1, TeamName: "Alpha", Wins: 8, Losses: 1, Movement: 2}}, "Week 10", nil
	}
	for range 2 {
		ranks, _, err := fetchCachedCFPRankingsWithFetcher(http.DefaultClient, c, "key", 2026, fetcher)
		if err != nil {
			t.Fatalf("fetch error = %v", err)
		}
		if ranks[0].Wins != 8 || ranks[0].Movement != 2 {
			t.Fatalf("cached team stats = %#v, want record and movement preserved", ranks[0])
		}
	}
	if fetches != 1 {
		t.Fatalf("upstream fetch count = %d, want 1", fetches)
	}
}

func TestDurationUntilNextCFPRankings(t *testing.T) {
	location, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.November, 10, 18, 0, 0, 0, location) // Tuesday, 6 PM MST
	if got, want := durationUntilNextCFPRankings(now), time.Hour; got != want {
		t.Fatalf("duration = %s, want %s", got, want)
	}
}

func TestFormatCFPRankings(t *testing.T) {
	got := formatCFPRankings([]cfpRank{{Rank: 1, TeamName: "Alpha", Wins: 9, Movement: 2}, {Rank: 12, TeamName: "Beta", Wins: 7, Losses: 2, Movement: -1}}, "Week 10")
	want := []string{"### CFP Rankings (Week 10)", "| Rank | Team | Record | Movement |", "| ---: | --- | :---: | :---: |", "| 1 | Alpha | 9-0-0 | 🟢 ▲ 2 |", "| 12 | Beta | 7-2-0 | 🔴 ▼ 1 |", "Source: [College Football Playoff](" + cfpRankingsURL + ")"}
	for _, line := range want {
		if !strings.Contains(got, line) {
			t.Errorf("formatted rankings missing %q:\n%s", line, got)
		}
	}
}
