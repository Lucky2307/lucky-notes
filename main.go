// deckpost — a note appears on the Deck.
//
// One process, two listeners:
//
//	8080 (public)   GET /            drop form
//	                GET /api/mine    this browser's visible notes (anon cookie)
//	                POST /send       save + push (JSON when Accept: application/json)
//	                POST /api/mine/delete   hide one of this browser's notes
//	8081 (display)  GET /            black kiosk page
//	                GET /wall        scrollable message archive (private)
//	                GET /api/feed    server-sent events
//	                GET /api/media   idle screensaver media list (private)
//	                GET /media/<name>  screensaver media files (private)
//	                POST /api/admin/{blackout,hide,clear}   (loopback only)
//
// No auth, no database, no rate limits. That is the point of v0.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/joho/godotenv"
)

//go:embed web/*.html web/matter.min.js web/fonts/*.woff2 web/favicon.svg web/og.png web/msg_notif.mp3
var webFS embed.FS

// Fonts are embedded and served by explicit name so the public listener never
// exposes the display page or other assets, only the font files it needs.
var fontFiles = map[string]string{
	"caveat-latin.woff2":          "web/fonts/caveat-latin.woff2",
	"fraunces-latin.woff2":        "web/fonts/fraunces-latin.woff2",
	"instrument-sans-latin.woff2": "web/fonts/instrument-sans-latin.woff2",
}

const (
	maxLimit   = 200 // most messages a single /api/messages request may return
	pingEvery  = 20 * time.Second
	holdMillis = 12000 // how long a note stays on screen

	// Anonymous per-browser identity: an opaque random token in an HttpOnly
	// cookie; only its SHA-256 hash is written to messages.json.
	ownerCookie    = "deck_anon"
	ownerCookieAge = 365 * 24 * 60 * 60 // one year

	// Send rate limiting (burst then cooldown). Per browser cookie is strict;
	// per-IP is deliberately looser so a shared NAT / household still works.
	rateWindow        = 20 * time.Second
	ownerRateBurst    = 3
	ownerRateCooldown = 30 * time.Second
	ipRateBurst       = 10
	ipRateCooldown    = 30 * time.Second
	rateSweepAge      = 1 * time.Hour
	rateSweepEvery    = 1 * time.Minute
)

var maxLen = 280

func init() {
	if err := loadDotEnv(".env"); err != nil {
		log.Printf(".env: %v", err)
	}
	if v := os.Getenv("MAX_LEN"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			maxLen = n
		}
	}
}

// loadDotEnv loads .env from the working directory via godotenv so
// `go run .` and the binary share the same settings as Docker Compose.
// Variables already present in the real environment always win; a missing
// file is not an error.
func loadDotEnv(path string) error {
	err := godotenv.Load(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

var (
	errEmpty   = errors.New("empty message")
	errTooLong = errors.New("message too long")
)

// ---------------------------------------------------------------- messages

type Message struct {
	ID        int64  `json:"id"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
	Hidden    bool   `json:"hidden,omitempty"`
}

// storeFile is the on-disk shape. One JSON file; atomic rewrite. Messages are
// kept indefinitely (no storage cap); Owners maps a hashed browser token to
// the message IDs that browser sent.
type storeFile struct {
	NextID   int64              `json:"next_id"`
	Blackout bool               `json:"blackout"`
	Messages []Message          `json:"messages"`
	Owners   map[string][]int64 `json:"owners,omitempty"`
}

type Store struct {
	mu       sync.Mutex
	path     string
	nextID   int64
	blackout bool
	msgs     []Message
	owners   map[string][]int64
}

func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "messages.json"), nextID: 1, owners: map[string][]int64{}}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var f storeFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.path, err)
	}
	s.nextID = f.NextID
	s.blackout = f.Blackout
	s.msgs = f.Messages
	if f.Owners != nil {
		s.owners = f.Owners
	}
	if s.nextID < 1 {
		s.nextID = 1
	}
	for _, m := range s.msgs {
		if m.ID >= s.nextID {
			s.nextID = m.ID + 1
		}
	}
	s.pruneOwnersLocked()
	return s, nil
}

// indexOfIDLocked returns the index of the message with id, or -1.
// Message IDs are appended in increasing order, so binary search is safe.
func (s *Store) indexOfIDLocked(id int64) int {
	i := sort.Search(len(s.msgs), func(i int) bool { return s.msgs[i].ID >= id })
	if i < len(s.msgs) && s.msgs[i].ID == id {
		return i
	}
	return -1
}

// pruneOwnersLocked drops owner references to IDs that are no longer in the
// message store (legacy/edited files after a previous capped version).
func (s *Store) pruneOwnersLocked() {
	if len(s.owners) == 0 {
		return
	}
	present := make(map[int64]bool, len(s.msgs))
	for _, m := range s.msgs {
		present[m.ID] = true
	}
	for owner, ids := range s.owners {
		kept := make([]int64, 0, len(ids))
		for _, id := range ids {
			if present[id] {
				kept = append(kept, id)
			}
		}
		if len(kept) == 0 {
			delete(s.owners, owner)
		} else {
			s.owners[owner] = kept
		}
	}
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(storeFile{
		NextID:   s.nextID,
		Blackout: s.blackout,
		Messages: s.msgs,
		Owners:   s.owners,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Add saves a message and returns it. owner is the hashed browser token (may
// be empty if cookie generation failed); it is not part of the Message JSON.
func (s *Store) Add(body, owner string) (Message, error) {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if body == "" {
		return Message{}, errEmpty
	}
	if utf8.RuneCountInString(body) > maxLen {
		return Message{}, errTooLong
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	m := Message{ID: s.nextID, Body: body, CreatedAt: time.Now().Unix()}
	prevNextID := s.nextID
	prevMsgLen := len(s.msgs)
	ownersWasNil := s.owners == nil
	var prevIDs []int64
	hadOwner := false
	if owner != "" {
		prevIDs, hadOwner = s.owners[owner]
	}
	s.nextID++
	s.msgs = append(s.msgs, m)
	if owner != "" {
		if s.owners == nil {
			s.owners = map[string][]int64{}
		}
		s.owners[owner] = append(s.owners[owner], m.ID)
	}
	if err := s.saveLocked(); err != nil {
		s.nextID = prevNextID
		s.msgs = s.msgs[:prevMsgLen]
		if owner != "" {
			if hadOwner {
				s.owners[owner] = prevIDs
			} else {
				delete(s.owners, owner)
			}
			if ownersWasNil && len(s.owners) == 0 {
				s.owners = nil
			}
		}
		return Message{}, err
	}
	return m, nil
}

// After returns visible messages newer than id, oldest first.
func (s *Store) After(id int64) []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := sort.Search(len(s.msgs), func(i int) bool { return s.msgs[i].ID > id })
	out := make([]Message, 0, 4)
	for _, m := range s.msgs[start:] {
		if !m.Hidden {
			out = append(out, m)
		}
	}
	return out
}

// Recent returns the most recent visible messages (up to limit), oldest first.
// It scans backward from the end so large histories cost O(limit + hidden tail)
// instead of copying the whole store on every request.
func (s *Store) Recent(limit int) []Message {
	if limit < 1 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Message, 0, limit)
	for i := len(s.msgs) - 1; i >= 0 && len(out) < limit; i-- {
		if !s.msgs[i].Hidden {
			out = append(out, s.msgs[i])
		}
	}
	for l, r := 0, len(out)-1; l < r; l, r = l+1, r-1 {
		out[l], out[r] = out[r], out[l]
	}
	return out
}

// HideOwned hides a message only if it belongs to owner; returns false when the
// message is unknown or owned by someone else (no existence leak).
func (s *Store) HideOwned(id int64, owner string) (bool, error) {
	if owner == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := s.owners[owner]
	j := sort.Search(len(ids), func(i int) bool { return ids[i] >= id })
	if j >= len(ids) || ids[j] != id {
		return false, nil
	}
	i := s.indexOfIDLocked(id)
	if i < 0 {
		return false, nil
	}
	if s.msgs[i].Hidden {
		return true, nil
	}
	s.msgs[i].Hidden = true
	if err := s.saveLocked(); err != nil {
		s.msgs[i].Hidden = false
		return false, err
	}
	return true, nil
}

// Owned returns this sender's visible messages, newest first.
func (s *Store) Owned(owner string) []Message {
	if owner == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := s.owners[owner]
	if len(ids) == 0 {
		return nil
	}
	out := make([]Message, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		idx := s.indexOfIDLocked(ids[i])
		if idx >= 0 && !s.msgs[idx].Hidden {
			out = append(out, s.msgs[idx])
		}
	}
	return out
}

func (s *Store) MaxID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.msgs) == 0 {
		return 0
	}
	return s.msgs[len(s.msgs)-1].ID
}

func (s *Store) Hide(id int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexOfIDLocked(id)
	if i < 0 {
		return false, nil
	}
	if s.msgs[i].Hidden {
		return true, nil
	}
	s.msgs[i].Hidden = true
	if err := s.saveLocked(); err != nil {
		s.msgs[i].Hidden = false
		return false, err
	}
	return true, nil
}

func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prevMsgs := s.msgs
	prevOwners := s.owners
	s.msgs = nil
	s.owners = map[string][]int64{}
	if err := s.saveLocked(); err != nil {
		s.msgs = prevMsgs
		s.owners = prevOwners
		return err
	}
	return nil
}

func (s *Store) SetBlackout(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.blackout
	s.blackout = on
	if err := s.saveLocked(); err != nil {
		s.blackout = prev
		return err
	}
	return nil
}

func (s *Store) Blackout() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blackout
}

// --------------------------------------------------------------------- hub

type event struct {
	name string
	data interface{}
	id   int64
}

// Hub fans events out to every open SSE connection.
type Hub struct {
	mu   sync.Mutex
	subs map[chan event]struct{}
}

func NewHub() *Hub {
	return &Hub{subs: make(map[chan event]struct{})}
}

func (h *Hub) Subscribe() chan event {
	ch := make(chan event, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) Unsubscribe(ch chan event) {
	h.mu.Lock()
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
	h.mu.Unlock()
}

func (h *Hub) Broadcast(e event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
			// Stalled reader: evict and close its stream so EventSource
			// reconnects and resyncs instead of silently missing events.
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// --------------------------------------------------------------------- limiter

type rateBucket struct {
	count         int
	windowStart   time.Time
	cooldownUntil time.Time
	lastSeen      time.Time
}

// Limiter is a tiny in-memory burst-then-cooldown limiter keyed by anonymous
// browser owner hash and, as a fallback, client IP. State resets on restart.
type Limiter struct {
	mu        sync.Mutex
	buckets   map[string]*rateBucket
	lastSweep time.Time
	now       func() time.Time
}

func NewLimiter() *Limiter {
	return &Limiter{buckets: make(map[string]*rateBucket), now: time.Now}
}

func (l *Limiter) bucketLocked(key string) *rateBucket {
	b := l.buckets[key]
	if b == nil {
		b = &rateBucket{}
		l.buckets[key] = b
	}
	return b
}

func probeBucket(b *rateBucket, now time.Time) (bool, time.Duration) {
	if now.Before(b.cooldownUntil) {
		return false, b.cooldownUntil.Sub(now)
	}
	return true, 0
}

func commitBucket(b *rateBucket, now time.Time, burst int, window, cooldown time.Duration) {
	b.lastSeen = now
	if b.windowStart.IsZero() || now.Sub(b.windowStart) > window {
		b.count = 0
		b.windowStart = now
	}
	b.count++
	if b.count >= burst {
		b.cooldownUntil = now.Add(cooldown)
		b.count = 0
		b.windowStart = time.Time{}
	}
}

func (l *Limiter) sweepLocked(now time.Time) {
	if !l.lastSweep.IsZero() && now.Sub(l.lastSweep) < rateSweepEvery {
		return
	}
	l.lastSweep = now
	for k, b := range l.buckets {
		if now.Sub(b.lastSeen) > rateSweepAge {
			delete(l.buckets, k)
		}
	}
}

// AllowSend checks both the browser-owner bucket and the IP bucket without
// creating buckets for denied requests, so a flood of random cookies while an
// IP is cooling down cannot grow the map. Denied calls refresh lastSeen on the
// bucket enforcing the cooldown. Buckets are only committed if both allow.
func (l *Limiter) AllowSend(ownerKey, ipKey string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)

	if b := l.buckets[ownerKey]; b != nil {
		if ok, retry := probeBucket(b, now); !ok {
			b.lastSeen = now
			return false, retry
		}
	}
	if b := l.buckets[ipKey]; b != nil {
		if ok, retry := probeBucket(b, now); !ok {
			b.lastSeen = now
			return false, retry
		}
	}

	ob := l.bucketLocked(ownerKey)
	ib := l.bucketLocked(ipKey)
	commitBucket(ob, now, ownerRateBurst, rateWindow, ownerRateCooldown)
	commitBucket(ib, now, ipRateBurst, rateWindow, ipRateCooldown)
	return true, 0
}

func clientIP(r *http.Request) string {
	ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))
	if i := strings.IndexByte(ip, ','); i >= 0 {
		ip = strings.TrimSpace(ip[:i])
	}
	if ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

// --------------------------------------------------------------------- app

type App struct {
	store        *Store
	hub          *Hub
	tmpl         *template.Template
	limiter      *Limiter
	mediaDir     string
	idleSeconds  int
	imageSeconds int
	videoSeconds int
}

type dropData struct {
	MaxLen int
	Error  string
	Body   string
}

type wallData struct {
	IdleSeconds int
}

type sendResult struct {
	OK    bool   `json:"ok"`
	ID    int64  `json:"id,omitempty"`
	Error string `json:"error,omitempty"`
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("encode json: %v", err)
	}
}

// ------------------------------------------------------------ anonymous owner

func validOwnerToken(token string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(raw) == 32
}

func ownerHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if i := strings.IndexByte(proto, ','); i >= 0 {
		proto = proto[:i]
	}
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// ensureOwner returns the hashed anonymous browser token, minting and setting
// a long-lived HttpOnly cookie if the request arrived without a valid one.
func (a *App) ensureOwner(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(ownerCookie); err == nil && validOwnerToken(c.Value) {
		return ownerHash(c.Value)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		log.Printf("owner token: %v", err)
		return ""
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	http.SetCookie(w, &http.Cookie{
		Name:     ownerCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   ownerCookieAge,
		Expires:  time.Now().Add(time.Duration(ownerCookieAge) * time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
	})
	return ownerHash(token)
}

func (a *App) handleDrop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a.ensureOwner(w, r)
	a.renderDrop(w, http.StatusOK, dropData{MaxLen: maxLen})
}

func (a *App) renderDrop(w http.ResponseWriter, code int, data dropData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	if err := a.tmpl.ExecuteTemplate(w, "drop.html", data); err != nil {
		log.Printf("render drop: %v", err)
	}
}

func (a *App) handleSend(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	owner := a.ensureOwner(w, r)
	jsonReply := wantsJSON(r)
	var body string
	fail := func(code int, msg string) {
		if jsonReply {
			writeJSON(w, code, sendResult{Error: msg})
			return
		}
		a.renderDrop(w, code, dropData{
			MaxLen: maxLen,
			Error:  msg,
			Body:   body,
		})
	}

	if err := r.ParseForm(); err != nil {
		fail(http.StatusBadRequest, "That didn't fit.")
		return
	}

	body = r.FormValue("body")
	trimmed := strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if trimmed == "" {
		fail(http.StatusBadRequest, "Say something first.")
		return
	}
	if utf8.RuneCountInString(trimmed) > maxLen {
		fail(http.StatusBadRequest, fmt.Sprintf("Keep it under %d characters.", maxLen))
		return
	}
	if a.limiter != nil {
		ownerKey := "owner:" + owner
		if owner == "" {
			ownerKey = "owner:ip:" + clientIP(r)
		}
		if ok, retry := a.limiter.AllowSend(ownerKey, "ip:"+clientIP(r)); !ok {
			secs := int((retry + time.Second - 1) / time.Second)
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			fail(http.StatusTooManyRequests, fmt.Sprintf("Slow down — try again in %ds.", secs))
			return
		}
	}
	m, err := a.store.Add(body, owner)
	switch {
	case errors.Is(err, errEmpty):
		fail(http.StatusBadRequest, "Say something first.")
	case errors.Is(err, errTooLong):
		fail(http.StatusBadRequest, fmt.Sprintf("Keep it under %d characters.", maxLen))
	case err != nil:
		log.Printf("save: %v", err)
		fail(http.StatusInternalServerError, "Couldn't save that. Try again.")
	default:
		a.hub.Broadcast(event{name: "message", data: m, id: m.ID})
		if jsonReply {
			writeJSON(w, http.StatusOK, sendResult{OK: true, ID: m.ID})
			return
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

func (a *App) handleDisplay(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := a.tmpl.ExecuteTemplate(w, "display.html", nil); err != nil {
		log.Printf("render display: %v", err)
	}
}

func (a *App) handleWall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := a.tmpl.ExecuteTemplate(w, "wall.html", wallData{IdleSeconds: a.idleSeconds}); err != nil {
		log.Printf("render wall: %v", err)
	}
}

// ------------------------------------------------------------- screensaver media

// Browser-native formats only: the server never transcodes, it walks the media
// folder (including subfolders) and streams files to the kiosk. The public
// listener never exposes either route.
var mediaKindByExt = map[string]string{
	".jpg":  "image",
	".jpeg": "image",
	".jfif": "image",
	".png":  "image",
	".webp": "image",
	".gif":  "image",
	".avif": "image",
	".mp4":  "video",
	".webm": "video",
	".m4v":  "video",
	".mov":  "video",
}

var mediaTypeByExt = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".jfif": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".gif":  "image/gif",
	".avif": "image/avif",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".m4v":  "video/x-m4v",
	".mov":  "video/quicktime",
}

type mediaItem struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Kind string `json:"kind"`
}

type mediaList struct {
	IdleSeconds  int         `json:"idleSeconds"`
	ImageSeconds int         `json:"imageSeconds"`
	VideoSeconds int         `json:"videoSeconds"`
	Items        []mediaItem `json:"items"`
}

// scanMedia walks the media folder (including subdirectories) on every call
// so files and folders dropped in while the server is running show up on the
// next screensaver activation. Hidden files/directories, symlinks, and
// unsupported extensions are skipped.
func (a *App) scanMedia() []mediaItem {
	items := []mediaItem{}
	if a.mediaDir == "" {
		return items
	}
	_ = filepath.WalkDir(a.mediaDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if p == a.mediaDir {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(a.mediaDir, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		kind, ok := mediaKindByExt[strings.ToLower(filepath.Ext(relSlash))]
		if !ok {
			return nil
		}
		items = append(items, mediaItem{
			Name: relSlash,
			URL:  "/media/" + escapeMediaPath(relSlash),
			Kind: kind,
		})
		return nil
	})
	return items
}

func escapeMediaPath(relSlash string) string {
	parts := strings.Split(relSlash, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func (a *App) handleMediaList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, mediaList{
		IdleSeconds:  a.idleSeconds,
		ImageSeconds: a.imageSeconds,
		VideoSeconds: a.videoSeconds,
		Items:        a.scanMedia(),
	})
}

// handleMediaFile streams one file from the media folder (including nested
// directories) with Range support (needed for video). Every path segment must
// be a plain non-hidden name with no traversal; the resolved file must stay
// inside the media folder, and must carry an allowed extension and be a
// regular file (symlinks are refused).
func (a *App) handleMediaFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.mediaDir == "" {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/media/")
	if name == "" {
		http.NotFound(w, r)
		return
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") ||
			strings.ContainsAny(seg, "\\\x00") || filepath.VolumeName(seg) != "" || filepath.IsAbs(seg) {
			http.NotFound(w, r)
			return
		}
	}
	ctype, ok := mediaTypeByExt[strings.ToLower(filepath.Ext(name))]
	if !ok {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(a.mediaDir, filepath.FromSlash(name))
	info, err := os.Lstat(full)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	rootReal, err := filepath.EvalSymlinks(a.mediaDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	fullReal, err := filepath.EvalSymlinks(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	rel, err := filepath.Rel(rootReal, fullReal)
	if err != nil || rel == "." || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(fullReal)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// handleOGImage serves the public 1200x630 link-preview image for
// Open Graph / Twitter cards.
func (a *App) handleOGImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	raw, err := webFS.ReadFile("web/og.png")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(raw)
}

// handleFavicon serves the embedded clover site icon on both listeners.
func (a *App) handleFavicon(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	raw, err := webFS.ReadFile("web/favicon.svg")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(raw)
}

// handleNotifySound serves the embedded new-note chime to the private display
// pages (never the public listener).
func (a *App) handleNotifySound(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	raw, err := webFS.ReadFile("web/msg_notif.mp3")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(raw)
}

// handleMatter serves the vendored physics engine (Matter.js, MIT) to the
// display page. Like the display routes, it exists only on the private port.
func (a *App) handleMatter(w http.ResponseWriter, r *http.Request) {
	raw, err := webFS.ReadFile("web/matter.min.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}

// handleFont serves a vendored webfont (OFL). Only an allowlist is reachable;
// there is no directory listing on either listener.
func (a *App) handleFont(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/fonts/")
	path, ok := fontFiles[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	raw, err := webFS.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(raw)
}

// handleMine returns this browser's non-hidden notes (newest first) based on
// the anonymous token cookie. It never accepts an owner identifier from the
// request, so one visitor cannot ask for another visitor's notes.
func (a *App) handleMine(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var owner string
	if c, err := r.Cookie(ownerCookie); err == nil && validOwnerToken(c.Value) {
		owner = ownerHash(c.Value)
	}
	msgs := a.store.Owned(owner)
	if msgs == nil {
		msgs = []Message{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(msgs); err != nil {
		log.Printf("encode mine: %v", err)
	}
}

// handleMineDelete hides one of the cookie owner's own notes and broadcasts
// the normal hide event, so the Deck removes it from the wall too.
func (a *App) handleMineDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, sendResult{Error: "That didn't fit."})
		return
	}
	id, err := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, sendResult{Error: "id must be a number"})
		return
	}
	var owner string
	if c, err := r.Cookie(ownerCookie); err == nil && validOwnerToken(c.Value) {
		owner = ownerHash(c.Value)
	}
	found, err := a.store.HideOwned(id, owner)
	if err != nil {
		log.Printf("hide owned: %v", err)
		writeJSON(w, http.StatusInternalServerError, sendResult{Error: "Couldn't delete that. Try again."})
		return
	}
	if !found {
		writeJSON(w, http.StatusNotFound, sendResult{Error: "No such note."})
		return
	}
	a.hub.Broadcast(event{name: "hide", data: map[string]int64{"id": id}})
	writeJSON(w, http.StatusOK, sendResult{OK: true, ID: id})
}

// handleMessages returns the most recent visible messages, oldest first. The
// display uses it to rebuild its pile after a reload or an un-blackout; the
// SSE feed only ever carries new events.
func (a *App) handleMessages(w http.ResponseWriter, r *http.Request) {
	limit := 40
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= maxLimit {
			limit = n
		}
	}

	msgs := a.store.Recent(limit)
	if msgs == nil {
		msgs = []Message{}
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(msgs); err != nil {
		log.Printf("encode messages: %v", err)
	}
}

// handleFeed is the SSE endpoint. Fresh loads get no backlog; reconnects get
// whatever they missed via Last-Event-ID.
func (a *App) handleFeed(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	// Subscribe before snapshotting so nothing can slip between the two.
	ch := a.hub.Subscribe()
	defer a.hub.Unsubscribe(ch)

	if err := writeEvent(w, "state", map[string]bool{"blackout": a.store.Blackout()}, 0); err != nil {
		return
	}

	lastID := a.store.MaxID() // fresh connection: only future messages
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			lastID = n
		}
	}
	for _, m := range a.store.After(lastID) {
		if err := writeEvent(w, "message", m, m.ID); err != nil {
			return
		}
		lastID = m.ID
	}
	fl.Flush()

	ping := time.NewTicker(pingEvery)
	defer ping.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			if e.id > 0 {
				if e.id <= lastID {
					continue
				}
				lastID = e.id
			}
			if err := writeEvent(w, e.name, e.data, e.id); err != nil {
				return
			}
			fl.Flush()
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

func writeEvent(w io.Writer, name string, data interface{}, id int64) error {
	if id > 0 {
		if _, err := fmt.Fprintf(w, "id: %d\n", id); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, raw)
	return err
}

// ------------------------------------------------------------------- admin

func isLocalAdminHost(host string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// adminRequestAllowed guards the loopback-only admin endpoints against
// cross-site browser requests and DNS rebinding: POST only, local Host, a
// browser Origin (when sent) must also be local, and cross-site fetch metadata
// is refused. The CLI sends none of those browser headers, so it still works.
func adminRequestAllowed(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if !isLocalAdminHost(strings.Trim(host, "[]")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !isLocalAdminHost(u.Hostname()) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return false
		}
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	return true
}

func (a *App) handleBlackout(w http.ResponseWriter, r *http.Request) {
	if !adminRequestAllowed(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	on := r.FormValue("on") == "1"
	if err := a.store.SetBlackout(on); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.hub.Broadcast(event{name: "state", data: map[string]bool{"blackout": on}})
	fmt.Fprintf(w, "blackout %s\n", map[bool]string{true: "on", false: "off"}[on])
}

func (a *App) handleHide(w http.ResponseWriter, r *http.Request) {
	if !adminRequestAllowed(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "id must be a number", http.StatusBadRequest)
		return
	}
	found, err := a.store.Hide(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !found {
		http.Error(w, "no such message", http.StatusNotFound)
		return
	}
	a.hub.Broadcast(event{name: "hide", data: map[string]int64{"id": id}})
	fmt.Fprintf(w, "hidden %d\n", id)
}

func (a *App) handleClear(w http.ResponseWriter, r *http.Request) {
	if !adminRequestAllowed(w, r) {
		return
	}
	if err := a.store.Clear(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.hub.Broadcast(event{name: "clear", data: struct{}{}})
	fmt.Fprintln(w, "cleared")
}

// -------------------------------------------------------------------- serve

func runServe() error {
	store, err := OpenStore(env("DATA_DIR", "data"))
	if err != nil {
		return err
	}
	tmpl, err := template.ParseFS(webFS, "web/*.html")
	if err != nil {
		return err
	}
	var limiter *Limiter
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("RATE_LIMIT")), "off") {
		limiter = NewLimiter()
	}
	idleSeconds := envInt("IDLE_SECONDS", 120)
	imageSeconds := envInt("IMAGE_SECONDS", 10)
	if imageSeconds < 1 {
		imageSeconds = 10
	}
	videoSeconds := envInt("VIDEO_SECONDS", 30)
	if videoSeconds < 1 {
		videoSeconds = 30
	}
	app := &App{
		store:        store,
		hub:          NewHub(),
		tmpl:         tmpl,
		limiter:      limiter,
		mediaDir:     env("MEDIA_DIR", env("MEDIA_HOST_PATH", "media")),
		idleSeconds:  idleSeconds,
		imageSeconds: imageSeconds,
		videoSeconds: videoSeconds,
	}

	pub := http.NewServeMux()
	pub.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		app.handleDrop(w, r)
	})
	pub.HandleFunc("/fonts/", app.handleFont)
	pub.HandleFunc("/favicon.svg", app.handleFavicon)
	pub.HandleFunc("/og.png", app.handleOGImage)
	pub.HandleFunc("/api/mine", app.handleMine)
	pub.HandleFunc("/api/mine/delete", app.handleMineDelete)
	pub.HandleFunc("/matter.min.js", app.handleMatter)
	pub.HandleFunc("/send", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		app.handleSend(w, r)
	})

	disp := http.NewServeMux()
	disp.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		app.handleDisplay(w, r)
	})
	disp.HandleFunc("/wall", app.handleWall)
	disp.HandleFunc("/api/feed", app.handleFeed)
	disp.HandleFunc("/api/messages", app.handleMessages)
	disp.HandleFunc("/api/media", app.handleMediaList)
	disp.HandleFunc("/media/", app.handleMediaFile)
	disp.HandleFunc("/matter.min.js", app.handleMatter)
	disp.HandleFunc("/msg_notif.mp3", app.handleNotifySound)
	disp.HandleFunc("/fonts/", app.handleFont)
	disp.HandleFunc("/favicon.svg", app.handleFavicon)
	disp.HandleFunc("/api/admin/blackout", app.handleBlackout)
	disp.HandleFunc("/api/admin/hide", app.handleHide)
	disp.HandleFunc("/api/admin/clear", app.handleClear)

	// PUBLIC_PORT / WALL_PORT are the Compose-facing names in .env; PORT /
	// DISPLAY_PORT remain the direct overrides (and what containers set).
	pubAddr := env("BIND_ADDR", "127.0.0.1") + ":" + env("PORT", env("PUBLIC_PORT", "8080"))
	dispAddr := env("BIND_ADDR", "127.0.0.1") + ":" + env("DISPLAY_PORT", env("WALL_PORT", "8081"))

	s1 := &http.Server{
		Addr:              pubAddr,
		Handler:           pub,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	s2 := &http.Server{
		Addr:              dispAddr,
		Handler:           disp,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		// No ReadTimeout/WriteTimeout: /api/feed is a long-lived SSE stream.
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 2)
	go func() { errc <- s1.ListenAndServe() }()
	go func() { errc <- s2.ListenAndServe() }()

	log.Printf("public  http://%s/  (drop form)", pubAddr)
	log.Printf("display http://%s/  (kiosk page)", dispAddr)
	if idleSeconds > 0 {
		log.Printf("media   %s (%d files; screensaver after %ds, images %ds, videos %ds)",
			app.mediaDir, len(app.scanMedia()), idleSeconds, imageSeconds, videoSeconds)
	}

	select {
	case <-ctx.Done():
	case err := <-errc:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}

	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s1.Shutdown(shutdown)
	_ = s2.Shutdown(shutdown)
	return nil
}

// ---------------------------------------------------------------------- cli

func runClient(args []string) error {
	base := "http://127.0.0.1:" + env("DISPLAY_PORT", env("WALL_PORT", "8081"))

	switch args[0] {
	case "serve":
		return runServe()

	case "blackout":
		if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
			return errors.New("usage: deckpost blackout on|off")
		}
		on := "0"
		if args[1] == "on" {
			on = "1"
		}
		out, err := post(base, "/api/admin/blackout", url.Values{"on": {on}})
		if err != nil {
			return err
		}
		fmt.Print(out)

	case "hide":
		if len(args) != 2 {
			return errors.New("usage: deckpost hide <id>")
		}
		if _, err := strconv.ParseInt(args[1], 10, 64); err != nil {
			return fmt.Errorf("hide: %q is not an id", args[1])
		}
		out, err := post(base, "/api/admin/hide", url.Values{"id": {args[1]}})
		if err != nil {
			return err
		}
		fmt.Print(out)

	case "clear":
		out, err := post(base, "/api/admin/clear", nil)
		if err != nil {
			return err
		}
		fmt.Print(out)

	case "-h", "--help", "help":
		usage()

	default:
		return fmt.Errorf("unknown command %q (try: deckpost help)", args[0])
	}
	return nil
}

func post(base, path string, form url.Values) (string, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.PostForm(base+path, form)
	if err != nil {
		return "", fmt.Errorf("%v (is deckpost running?)", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	return string(raw), nil
}

func usage() {
	fmt.Fprint(os.Stderr, `deckpost — a note appears on the Deck

  deckpost                 run the server (same as "deckpost serve")
  deckpost blackout on|off  hide/show the screen without stopping anything
  deckpost hide <id>        hide one message
  deckpost clear            forget every message

env:
  A .env file in the working directory is loaded at startup; existing
  environment variables take precedence over it.

  BIND_ADDR=127.0.0.1  listen address (0.0.0.0 in containers)
  PORT / PUBLIC_PORT=8080    public listener (tunnelled)
  DISPLAY_PORT / WALL_PORT=8081  display listener (loopback only)
  DATA_DIR=data      where messages.json lives
  MAX_LEN=280        message length cap
  RATE_LIMIT=off     disable the /send burst/cooldown limiter
  MEDIA_DIR / MEDIA_HOST_PATH=media  photos/videos folder (subfolders allowed)
  IDLE_SECONDS=120   idle time before the screensaver starts (0 disables)
  IMAGE_SECONDS=10   how long each image stays up
  VIDEO_SECONDS=30   how long each video stays up
`)
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return def
}

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		if err := runServe(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := runClient(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
