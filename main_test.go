package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func TestLoadDotEnv(t *testing.T) {
	keys := []string{
		"DECKPOST_TEST_A", "DECKPOST_TEST_B", "DECKPOST_TEST_C",
		"DECKPOST_TEST_D", "DECKPOST_TEST_E", "DECKPOST_TEST_F",
		"DECKPOST_TEST_G", "DECKPOST_TEST_OK",
	}
	for _, key := range keys {
		unsetEnvForTest(t, key)
	}
	t.Setenv("DECKPOST_TEST_C", "from-shell")

	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "# comment\r\n" +
		"\r\n" +
		"DECKPOST_TEST_A = plain value # inline comment\r\n" +
		"export DECKPOST_TEST_B=\"line1\\nline2\" # trailing\r\n" +
		"DECKPOST_TEST_C=ignored because shell wins\r\n" +
		"DECKPOST_TEST_D='single # not a comment'\r\n" +
		"DECKPOST_TEST_E=\r\n" +
		"DECKPOST_TEST_G=escaped\\value\r\n" +
		"DECKPOST_TEST_OK=still-loaded\r\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := loadDotEnv(path); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}

	want := map[string]string{
		"DECKPOST_TEST_A":  "plain value",
		"DECKPOST_TEST_B":  "line1\nline2",
		"DECKPOST_TEST_C":  "from-shell",
		"DECKPOST_TEST_D":  "single # not a comment",
		"DECKPOST_TEST_E":  "",
		"DECKPOST_TEST_G":  "escaped\\value",
		"DECKPOST_TEST_OK": "still-loaded",
	}
	for key, expected := range want {
		got, ok := os.LookupEnv(key)
		if !ok {
			t.Errorf("%s not set", key)
			continue
		}
		if got != expected {
			t.Errorf("%s = %q, want %q", key, got, expected)
		}
	}
	if _, ok := os.LookupEnv("DECKPOST_TEST_F"); ok {
		t.Errorf("malformed .env content should not be loaded")
	}
}

func TestLoadDotEnvMalformed(t *testing.T) {
	keys := []string{"DECKPOST_TEST_F"}
	for _, key := range keys {
		unsetEnvForTest(t, key)
	}
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("DECKPOST_TEST_F=\"unterminated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadDotEnv(path); err == nil {
		t.Fatal("expected an error for an unterminated quote")
	}
}

func TestLoadDotEnvMissingFile(t *testing.T) {
	if err := loadDotEnv(filepath.Join(t.TempDir(), "missing.env")); err != nil {
		t.Fatalf("missing .env should be ignored, got %v", err)
	}
}

func TestLimiterBurstCooldownSweepAndDeniedRequests(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter()
	l.now = func() time.Time { return now }

	for i := 0; i < ownerRateBurst; i++ {
		if ok, _ := l.AllowSend("owner:a", "ip:1"); !ok {
			t.Fatalf("burst send %d should be allowed", i+1)
		}
	}
	if ok, retry := l.AllowSend("owner:a", "ip:1"); ok || retry != ownerRateCooldown {
		t.Fatalf("expected cooldown denial %v, got ok=%v retry=%v", ownerRateCooldown, ok, retry)
	}
	now = now.Add(ownerRateCooldown + time.Millisecond)
	if ok, _ := l.AllowSend("owner:a", "ip:1"); !ok {
		t.Fatal("send after cooldown should be allowed")
	}

	// Exhaust one IP bucket, then flood it with fresh owner keys while it is
	// cooling down. None of those denied calls may create buckets.
	now = time.Unix(2000, 0)
	for i := 0; i < ipRateBurst; i++ {
		if ok, _ := l.AllowSend(fmt.Sprintf("owner:fill-%d", i), "ip:2"); !ok {
			t.Fatalf("IP burst send %d should be allowed", i+1)
		}
	}
	l.mu.Lock()
	before := len(l.buckets)
	l.mu.Unlock()
	for i := 0; i < 500; i++ {
		if ok, _ := l.AllowSend(fmt.Sprintf("owner:rand-%d", i), "ip:2"); ok {
			t.Fatalf("send %d should be denied by IP cooldown", i)
		}
	}
	l.mu.Lock()
	afterDenied := len(l.buckets)
	l.mu.Unlock()
	if afterDenied != before {
		t.Fatalf("denied requests created buckets: %d -> %d", before, afterDenied)
	}

	// Time-based sweep removes idle buckets without scanning per request.
	now = now.Add(rateSweepAge + rateSweepEvery)
	if ok, _ := l.AllowSend("owner:fresh", "ip:3"); !ok {
		t.Fatal("fresh send after sweep should be allowed")
	}
	l.mu.Lock()
	afterSweep := len(l.buckets)
	l.mu.Unlock()
	if afterSweep != 2 {
		t.Fatalf("expected only the two new buckets after sweep, got %d", afterSweep)
	}
}

func TestStoreRollbackOnSaveFailure(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("one", "owner1"); err != nil {
		t.Fatal(err)
	}
	goodPath := s.path
	// Point the store at a missing directory so every save fails.
	s.path = filepath.Join(dir, "missing", "messages.json")

	if _, err := s.Add("two", "owner2"); err == nil {
		t.Fatal("expected Add to fail when save fails")
	}
	if s.nextID != 2 || len(s.msgs) != 1 || s.msgs[0].Body != "one" {
		t.Fatalf("Add was not rolled back: nextID=%d msgs=%+v", s.nextID, s.msgs)
	}
	if _, ok := s.owners["owner2"]; ok {
		t.Fatalf("Add left owner2 behind after failed save")
	}
	if len(s.owners["owner1"]) != 1 {
		t.Fatalf("Add damaged existing owner mapping: %+v", s.owners)
	}

	if found, err := s.Hide(1); err == nil || found {
		t.Fatalf("Hide should fail and report not found: found=%v err=%v", found, err)
	}
	if s.msgs[0].Hidden {
		t.Fatal("Hide was not rolled back")
	}
	if found, err := s.HideOwned(1, "owner1"); err == nil || found {
		t.Fatalf("HideOwned should fail and report not found: found=%v err=%v", found, err)
	}
	if s.msgs[0].Hidden {
		t.Fatal("HideOwned was not rolled back")
	}
	if err := s.SetBlackout(true); err == nil {
		t.Fatal("SetBlackout should fail when save fails")
	}
	if s.Blackout() {
		t.Fatal("SetBlackout was not rolled back")
	}
	if err := s.Clear(); err == nil {
		t.Fatal("Clear should fail when save fails")
	}
	if len(s.msgs) != 1 || len(s.owners["owner1"]) != 1 {
		t.Fatalf("Clear was not rolled back: msgs=%d owners=%+v", len(s.msgs), s.owners)
	}

	s.path = goodPath
	m, err := s.Add("ok", "owner1")
	if err != nil {
		t.Fatalf("Add after restoring path: %v", err)
	}
	if m.ID != 2 {
		t.Fatalf("expected next ID 2 after rollback, got %d", m.ID)
	}
}

func TestHubEvictsStalledSubscriber(t *testing.T) {
	h := NewHub()
	ch := h.Subscribe()
	for i := 0; i < cap(ch); i++ {
		h.Broadcast(event{name: "message", data: i, id: int64(i + 1)})
	}
	h.Broadcast(event{name: "message", data: "overflow", id: 99})
	h.mu.Lock()
	remaining := len(h.subs)
	h.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("stalled subscriber not evicted: %d remain", remaining)
	}
	count := 0
	for range ch {
		count++
		if count > cap(ch)+1 {
			t.Fatal("evicted subscriber channel was not closed")
		}
	}
	if count != cap(ch) {
		t.Fatalf("expected %d buffered events then close, drained %d", cap(ch), count)
	}
	h.Unsubscribe(ch) // must be a harmless no-op after eviction
	h.Broadcast(event{name: "message", data: "after"})
}

func TestScanAndServeNestedMedia(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "album one", "inner")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("root.png", "root-bytes")
	write("album one/inner/pic.jpg", "nested-bytes")
	write("album one/clip.WEBM", "video-bytes")
	write("album one/notes.txt", "ignored")
	write(".hidden/secret.png", "hidden-dir")
	write(".dot.png", "hidden-file")

	a := &App{mediaDir: dir}
	items := a.scanMedia()
	got := map[string]mediaItem{}
	for _, it := range items {
		got[it.Name] = it
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 media items, got %d: %+v", len(items), items)
	}
	if it, ok := got["album one/inner/pic.jpg"]; !ok || it.Kind != "image" || it.URL != "/media/album%20one/inner/pic.jpg" {
		t.Fatalf("nested image item wrong: %+v", got["album one/inner/pic.jpg"])
	}
	if it, ok := got["album one/clip.WEBM"]; !ok || it.Kind != "video" || it.URL != "/media/album%20one/clip.WEBM" {
		t.Fatalf("nested video item wrong: %+v", got["album one/clip.WEBM"])
	}
	if _, ok := got["root.png"]; !ok {
		t.Fatalf("root media item missing: %+v", items)
	}

	for _, tc := range []struct {
		path string
		code int
		body string
		ct   string
	}{
		{"/media/album%20one/inner/pic.jpg", http.StatusOK, "nested-bytes", "image/jpeg"},
		{"/media/root.png", http.StatusOK, "root-bytes", "image/png"},
		{"/media/album%20one/clip.WEBM", http.StatusOK, "video-bytes", "video/webm"},
		{"/media/album%20one/notes.txt", http.StatusNotFound, "", ""},
		{"/media/.hidden/secret.png", http.StatusNotFound, "", ""},
		{"/media/album%20one/../root.png", http.StatusNotFound, "", ""},
		{"/media/album%20one/inner/../../root.png", http.StatusNotFound, "", ""},
		{"/media/album%20one/inner/", http.StatusNotFound, "", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		w := httptest.NewRecorder()
		a.handleMediaFile(w, r)
		res := w.Result()
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != tc.code {
			t.Errorf("%s: status %d, want %d", tc.path, res.StatusCode, tc.code)
			continue
		}
		if tc.code == http.StatusOK {
			if string(raw) != tc.body {
				t.Errorf("%s: body %q, want %q", tc.path, raw, tc.body)
			}
			if got := res.Header.Get("Content-Type"); got != tc.ct {
				t.Errorf("%s: content-type %q, want %q", tc.path, got, tc.ct)
			}
		}
	}
}

func TestAdminRequestAllowed(t *testing.T) {
	check := func(name string, method, host, origin, fetchSite string, want bool) {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:18081/api/admin/clear", nil)
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if fetchSite != "" {
			r.Header.Set("Sec-Fetch-Site", fetchSite)
		}
		w := httptest.NewRecorder()
		if got := adminRequestAllowed(w, r); got != want {
			t.Errorf("%s: adminRequestAllowed = %v, want %v (status %d)", name, got, want, w.Code)
		}
	}

	check("CLI local POST", http.MethodPost, "127.0.0.1:18081", "", "", true)
	check("same-origin localhost POST", http.MethodPost, "localhost:18081", "http://localhost:18081", "same-origin", true)
	check("IPv6 loopback POST", http.MethodPost, "[::1]:18081", "", "", true)
	check("GET rejected", http.MethodGet, "127.0.0.1:18081", "", "", false)
	check("foreign Host rejected", http.MethodPost, "evil.example:18081", "", "", false)
	check("foreign Origin rejected", http.MethodPost, "127.0.0.1:18081", "http://evil.example", "", false)
	check("null Origin rejected", http.MethodPost, "127.0.0.1:18081", "null", "", false)
	check("cross-site fetch rejected", http.MethodPost, "127.0.0.1:18081", "", "cross-site", false)
}
