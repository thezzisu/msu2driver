package sources

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/thezzisu/msu2driver/internal/config"
)

func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("MSU2_TEST_SOURCE_MODE")
	if mode == "" {
		return
	}
	switch mode {
	case "stream":
		fmt.Printf(`{"PetMood":"attention","val":1,"scheme":%q}`+"\n", os.Getenv("MSU2_COLOR_SCHEME"))
		fmt.Println(`{"PetMood":"done_high","val":2}`)
		// Echo scheme updates received via stdin NDJSON until EOF.
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var msg struct {
				Type   string `json:"type"`
				Scheme string `json:"scheme"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) == nil && msg.Type == "context" {
				fmt.Printf(`{"PetMood":"done_high","val":2,"scheme":%q}`+"\n", msg.Scheme)
			}
		}
		os.Exit(0)
	case "poll":
		fmt.Println(`{"poll_ok":true,"val":99}`)
		os.Exit(0)
	}
}

func intPtr(v int) *int { return &v }

func TestStreamAndPollAndTTL(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mgr := New(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr.StartWithContext(ctx, map[string]config.Source{
		"s1": {
			Name:     "s1",
			Mode:     "stream",
			Command:  []string{exe, "-test.run=TestHelperProcess"},
			Env:      map[string]string{"MSU2_TEST_SOURCE_MODE": "stream"},
			Priority: intPtr(10),
			TTL:      "5s",
		},
		"p1": {
			Name:     "p1",
			Mode:     "poll",
			Command:  []string{exe, "-test.run=TestHelperProcess"},
			Env:      map[string]string{"MSU2_TEST_SOURCE_MODE": "poll"},
			Interval: "2s",
			Timeout:  "2s",
			Priority: intPtr(20),
			TTL:      "5s",
		},
	}, ContextInfo{Theme: "dark", Scheme: "dark"})

	deadline := time.Now().Add(3 * time.Second)
	var merged map[string]any
	for time.Now().Before(deadline) {
		merged = map[string]any{}
		mgr.MergeInto(time.Now(), merged)
		if merged["PetMood"] == "done_high" && merged["poll_ok"] == true {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if merged["PetMood"] != "done_high" {
		t.Fatalf("expected stream PetMood=done_high, got %v", merged)
	}
	if merged["poll_ok"] != true {
		t.Fatalf("expected poll_ok=true, got %v", merged)
	}
	// Higher priority p1 overrides val from s1.
	if merged["val"] != float64(99) {
		t.Fatalf("expected priority-20 val=99, got %v", merged["val"])
	}

	// Verify live stdin NDJSON context update reaches stream child without restart.
	mgr.UpdateContext(ContextInfo{Theme: "light", Scheme: "light"})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		merged = map[string]any{}
		mgr.MergeInto(time.Now(), merged)
		if merged["scheme"] == "light" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if merged["scheme"] != "light" {
		t.Fatalf("expected live stdin context update scheme=light, got %v", merged)
	}

	// Verify TTL expiration drops stale data cleanly.
	expired := map[string]any{}
	mgr.MergeInto(time.Now().Add(10*time.Second), expired)
	if len(expired) != 0 {
		t.Fatalf("expected empty map after TTL, got %v", expired)
	}

	// Stop closes stdin and must exit promptly.
	done := make(chan struct{})
	go func() {
		mgr.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Manager.Stop timed out")
	}
}
