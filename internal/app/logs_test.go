package app_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"nelan/internal/app"
)

func TestLogStoreRingBufferFormatClearAndRedact(t *testing.T) {
	logs := app.NewLogStore(3)
	for i := 1; i <= 5; i++ {
		logs.Addf(app.LogInfo, "entry-%d", i)
	}
	entries := logs.Entries()
	if len(entries) != 3 {
		t.Fatalf("len(entries) = %d, want 3", len(entries))
	}
	for i, want := range []string{"entry-3", "entry-4", "entry-5"} {
		if entries[i].Message != want {
			t.Fatalf("entries[%d].Message = %q, want %q", i, entries[i].Message, want)
		}
	}
	formatted := logs.FormatAll()
	if !strings.Contains(formatted, "[INFO] entry-3") || !strings.Contains(formatted, "[INFO] entry-5") {
		t.Fatalf("unexpected FormatAll: %q", formatted)
	}
	select {
	case <-logs.Changes():
	default:
		t.Fatal("expected change signal")
	}

	logs.Clear()
	if len(logs.Entries()) != 0 || logs.FormatAll() != "" {
		t.Fatal("expected empty logs after Clear")
	}

	if got := app.RedactURL("https://user:secret@vpn.example.org/passport/v1/auth/cas?ticket=ST-12345#frag"); got != "https://vpn.example.org/passport/v1/auth/cas" {
		t.Fatalf("RedactURL = %q", got)
	}
}

func TestLogStoreConcurrentAccess(t *testing.T) {
	logs := app.NewLogStore(50)
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 30 {
				logs.Add(app.LogWarn, fmt.Sprintf("g%d-%d", id, i))
				_ = logs.Entries()
			}
		}(g)
	}
	wg.Wait()
	if len(logs.Entries()) != 50 {
		t.Fatalf("len(entries) = %d, want 50", len(logs.Entries()))
	}
}
