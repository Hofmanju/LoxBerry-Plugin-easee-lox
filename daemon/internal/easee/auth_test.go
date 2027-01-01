package easee

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeEasee struct {
	mu     sync.Mutex
	calls  int
	status int
}

func (f *fakeEasee) RoundTrip(*http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.calls++
	st := f.status
	f.mu.Unlock()
	time.Sleep(5 * time.Millisecond)
	body := `{"accessToken":"neu","refreshToken":"r","expiresIn":3600}`
	return &http.Response{StatusCode: st, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func testAuth(status int) (*Auth, *fakeEasee) {
	f := &fakeEasee{status: status}
	a := NewAuth("u", "p")
	a.httpClient = &http.Client{Transport: f}
	a.accessToken, a.refreshToken, a.expiresAt = "alt", "r", time.Now().Add(time.Minute)
	return a, f
}

// Schlaegt die Erneuerung fehl, gibt es keinen Login je Minute.
func TestRenewBacksOff(t *testing.T) {
	for status, want := range map[int]int{401: 2, 429: 1, 500: 2} { // 401/500: Refresh, dann Login
		a, f := testAuth(status)
		for i := 0; i < 20; i++ {
			if tok, err := a.AccessToken(context.Background()); err != nil || tok != "alt" {
				t.Fatalf("HTTP %d: alter Token gilt bis zum Ablauf: %q %v", status, tok, err)
			}
		}
		if f.calls != want {
			t.Errorf("HTTP %d: %d Aufrufe, want %d", status, f.calls, want)
		}
		a.expiresAt = time.Now().Add(-time.Second)
		if _, err := a.AccessToken(context.Background()); err == nil {
			t.Errorf("HTTP %d: abgelaufener Token darf nicht gelten", status)
		}
		// Nach der Wartezeit geht es weiter.
		f.status, a.failUntil = 200, time.Now()
		if tok, err := a.AccessToken(context.Background()); err != nil || tok != "neu" {
			t.Errorf("HTTP %d: danach %q %v", status, tok, err)
		}
	}
	if d := renewWait(1, ErrInvalidCredentials); d != 5*time.Minute {
		t.Errorf("401: %v", d)
	}
	if d := renewWait(50, errTooMany); d != 30*time.Minute {
		t.Errorf("Obergrenze: %v", d)
	}
}

func TestRenewOnce(t *testing.T) {
	a, f := testAuth(200)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.ForceRefresh(context.Background(), "alt"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if f.calls != 1 {
		t.Fatalf("%d gleichzeitige Abrufe", f.calls)
	}
}
