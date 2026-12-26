package sources

import (
	"context"
	"fmt"
	"io"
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
		fmt.Println(`{"PetMood":"attention","val":1}`)
		fmt.Println(`{"PetMood":"done_high","val":2}`)
		// Block until stdin closes (graceful EOF).
		_, _ = io.Copy(io.Discard, os.Stdin)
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

	mgr.Start(ctx, map[string]config.Source{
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
	})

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
