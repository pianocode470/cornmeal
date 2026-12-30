package update

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestLooksForUpdatesByItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var mu sync.Mutex
		var at []time.Duration
		var problem error
		// after lets time pass and returns when the checks so far happened.
		after := func(d time.Duration) []time.Duration {
			time.Sleep(d)
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(at)
		}
		ctx, cancel := context.WithCancel(t.Context())
		go keepChecking(ctx, func(context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			at = append(at, time.Since(start))
			return problem
		})
		if got := after(10 * time.Second); len(got) != 1 {
			t.Fatalf("%d checks in the first 10 seconds, want 1", len(got))
		}
		if got := after(24 * time.Hour); len(got) < 22 || len(got) > 25 {
			t.Fatalf("%d checks in a day, want about one an hour", len(got))
		}
		// Not online: try again soon instead of an hour later.
		mu.Lock()
		problem = errors.New("no internet")
		mu.Unlock()
		got := after(2 * time.Hour)
		wait := got[len(got)-1] - got[len(got)-2]
		if wait < retryAfter || wait > retryAfter+time.Minute {
			t.Errorf("tried again after %s, want about %s", wait, retryAfter)
		}
		cancel()
		if more := after(3 * time.Hour); len(more) != len(got) {
			t.Error("still checking after the app stopped")
		}
	})
}

func TestAutomaticCheckCanBeTurnedOff(t *testing.T) {
	g := newGitHub(t)
	m, _, _ := testManager(t, g, "v1.0.0")
	m.Run(t.Context()) // returns right away
	if m.Info().Auto {
		t.Error("says it looks by itself, but that is off")
	}
}
