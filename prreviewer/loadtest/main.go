
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

type teamMember struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	IsActive bool   `json:"is_active"`
}

type teamAddRequest struct {
	TeamName string       `json:"team_name"`
	Members  []teamMember `json:"members"`
}

type createPRRequest struct {
	ID       string `json:"pull_request_id"`
	Name     string `json:"pull_request_name"`
	AuthorID string `json:"author_id"`
}

type result struct {
	Latency time.Duration
	Status  int
	Err     bool
}

func main() {
	baseURL := os.Getenv("BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}

	client := &http.Client{
		Timeout: 5 * time.Second,
	}

	if err := createTeam(client, baseURL); err != nil {
		fmt.Println("prepare error:", err)
		return
	}

	concurrency := 20
	duration := 5 * time.Second

	var resultsMu sync.Mutex
	var results []result
	var total int64

	end := time.Now().Add(duration)
	var wg sync.WaitGroup

	for wid := 0; wid < concurrency; wid++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			localID := int64(workerID)
			for time.Now().Before(end) {
				reqID := atomic.AddInt64(&localID, 1)
				prID := fmt.Sprintf("pr-%d-%d", workerID, reqID)

				start := time.Now()
				status, err := createPR(client, baseURL, prID)
				lat := time.Since(start)

				res := result{
					Latency: lat,
					Status:  status,
					Err:     err != nil || status >= 400,
				}

				resultsMu.Lock()
				results = append(results, res)
				resultsMu.Unlock()

				atomic.AddInt64(&total, 1)
			}
		}(wid)
	}

	wg.Wait()

	if len(results) == 0 {
		fmt.Println("no requests executed")
		return
	}

	var latencies []float64
	var okCount, errCount int
	for _, r := range results {
		if r.Err {
			errCount++
		} else {
			okCount++
		}
		latencies = append(latencies, float64(r.Latency.Microseconds()))
	}

	sort.Float64s(latencies)
	p := func(q float64) float64 {
		if len(latencies) == 0 {
			return 0
		}
		idx := int(q*float64(len(latencies)-1) + 0.5)
		if idx < 0 {
			idx = 0
		}
		if idx >= len(latencies) {
			idx = len(latencies) - 1
		}
		return latencies[idx]
	}

	totalDur := duration.Seconds()
	rps := float64(len(results)) / totalDur

	avg := 0.0
	for _, v := range latencies {
		avg += v
	}
	avg /= float64(len(latencies))

	fmt.Printf("Load test: %d workers, %.0fs, total requests: %d\n", concurrency, totalDur, len(results))
	fmt.Printf("RPS: %.1f\n", rps)
	fmt.Printf("OK: %d, errors: %d\n", okCount, errCount)
	fmt.Printf("Latency (microseconds): avg=%.0f, p50=%.0f, p90=%.0f, p99=%.0f\n",
		avg, p(0.5), p(0.9), p(0.99))
}

func createTeam(client *http.Client, baseURL string) error {
	body := teamAddRequest{
		TeamName: "loadteam",
		Members: []teamMember{
			{UserID: "u1", Username: "Alice", IsActive: true},
			{UserID: "u2", Username: "Bob", IsActive: true},
			{UserID: "u3", Username: "Charlie", IsActive: true},
			{UserID: "u4", Username: "Dave", IsActive: true},
		},
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, baseURL+"/team/add", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("team/add status %d", resp.StatusCode)
	}
	return nil
}

func createPR(client *http.Client, baseURL, prID string) (int, error) {
	body := createPRRequest{
		ID:       prID,
		Name:     "Feature " + prID,
		AuthorID: "u1",
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, baseURL+"/pullRequest/create", bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	io.ReadAll(resp.Body)
	return resp.StatusCode, nil
}
