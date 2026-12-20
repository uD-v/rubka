// Package auth handles users, password hashing, TOTP, sessions and
// brute-force protection.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const pbkdf2Iter = 600_000

type User struct {
	Username   string    `json:"username"`
	PassHash   string    `json:"pass_hash"`
	TOTPSecret string    `json:"totp_secret,omitempty"`
	Created    time.Time `json:"created"`
	lastStep   uint64
}

type Session struct {
	Token   string    `json:"token"`
	User    string    `json:"user"`
	IP      string    `json:"ip"`
	Agent   string    `json:"agent"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

type Store struct {
	dir      string
	mu       sync.Mutex
	users    map[string]*User
	sessions map[string]*Session // keyed by sha256(token)
	fails    map[string][]time.Time
	usersMod time.Time
	sessMod  time.Time
}

var (
	ErrBadCredentials = errors.New("invalid username, password or code")
	ErrLocked         = errors.New("too many failed attempts, try again later")
)

const (
	maxFails   = 5
	failWindow = 15 * time.Minute
)

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, users: map[string]*User{}, sessions: map[string]*Session{}, fails: map[string][]time.Time{}}
	if err := s.refreshLocked(true); err != nil {
		return nil, err
	}
	return s, nil
}

// refreshLocked reloads users/sessions when another process (the CLI)
// changed the files on disk.
func (s *Store) refreshLocked(force bool) error {
	up := filepath.Join(s.dir, "users.json")
	if fi, err := os.Stat(up); err == nil && (force || !fi.ModTime().Equal(s.usersMod)) {
		b, err := os.ReadFile(up)
		if err != nil {
			return err
		}
		var us []*User
		if err := json.Unmarshal(b, &us); err != nil {
			return fmt.Errorf("users.json: %w", err)
		}
		old := s.users
		s.users = map[string]*User{}
		for _, u := range us {
			if o, ok := old[u.Username]; ok {
				u.lastStep = o.lastStep
			}
			s.users[u.Username] = u
		}
		s.usersMod = fi.ModTime()
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	sp := filepath.Join(s.dir, "sessions.json")
	if fi, err := os.Stat(sp); err == nil && (force || !fi.ModTime().Equal(s.sessMod)) {
		b, _ := os.ReadFile(sp)
		var ss []*Session
		_ = json.Unmarshal(b, &ss)
		now := time.Now()
		s.sessions = map[string]*Session{}
		for _, x := range ss {
			if x.Expires.After(now) {
				s.sessions[x.Token] = x
			}
		}
		s.sessMod = fi.ModTime()
	}
	return nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) saveUsersLocked() error {
	us := make([]*User, 0, len(s.users))
	for _, u := range s.users {
		us = append(us, u)
	}
	p := filepath.Join(s.dir, "users.json")
	if err := writeJSON(p, us); err != nil {
		return err
	}
	if fi, err := os.Stat(p); err == nil {
		s.usersMod = fi.ModTime()
	}
	return nil
}

func (s *Store) saveSessionsLocked() error {
	ss := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		ss = append(ss, x)
	}
	p := filepath.Join(s.dir, "sessions.json")
	if err := writeJSON(p, ss); err != nil {
		return err
	}
	if fi, err := os.Stat(p); err == nil {
		s.sessMod = fi.ModTime()
	}
	return nil
}

// HashPassword returns "pbkdf2-sha256$iter$salt$hash".
func HashPassword(pw string) string {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		panic(err)
	}
	h, err := pbkdf2.Key(sha256.New, pw, salt, pbkdf2Iter, 32)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", pbkdf2Iter,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(h))
}

func checkPassword(encoded, pw string) bool {
	p := strings.Split(encoded, "$")
	if len(p) != 4 || p[0] != "pbkdf2-sha256" {
		return false
	}
	iter, err := strconv.Atoi(p[1])
	if err != nil || iter < 1 {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(p[2])
	want, err2 := base64.RawStdEncoding.DecodeString(p[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// RandomPassword returns a readable random password.
func RandomPassword() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = alphabet[int(c)%len(alphabet)]
	}
	return string(out[:6]) + "-" + string(out[6:12]) + "-" + string(out[12:])
}

// SetUser creates or replaces a user. Pass totp="" to disable 2FA.
func (s *Store) SetUser(username, password, totp string) error {
	if username == "" {
		return errors.New("empty username")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.users[username]
	if u == nil {
		u = &User{Username: username, Created: time.Now().UTC()}
		s.users[username] = u
	}
	if password != "" {
		u.PassHash = HashPassword(password)
	}
	u.TOTPSecret = totp
	// invalidate sessions of this user
	for k, x := range s.sessions {
		if x.User == username {
			delete(s.sessions, k)
		}
	}
	_ = s.saveSessionsLocked()
	return s.saveUsersLocked()
}

func (s *Store) User(name string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.refreshLocked(false)
	u, ok := s.users[name]
	if !ok {
		return User{}, false
	}
	return *u, true
}

func (s *Store) HasUsers() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.users) > 0
}

func (s *Store) locked(ip string, now time.Time) bool {
	var keep []time.Time
	for _, t := range s.fails[ip] {
		if now.Sub(t) < failWindow {
			keep = append(keep, t)
		}
	}
	s.fails[ip] = keep
	return len(keep) >= maxFails
}

// Login verifies credentials and returns a new session token.
func (s *Store) Login(username, password, code, ip, agent string, ttl time.Duration) (string, *Session, error) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.refreshLocked(false)
	if s.locked(ip, now) {
		return "", nil, ErrLocked
	}
	fail := func() (string, *Session, error) {
		s.fails[ip] = append(s.fails[ip], now)
		return "", nil, ErrBadCredentials
	}
	u := s.users[username]
	if u == nil {
		checkPassword("pbkdf2-sha256$1000$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", password) // equalise timing a bit
		return fail()
	}
	if !checkPassword(u.PassHash, password) {
		return fail()
	}
	if u.TOTPSecret != "" {
		step, ok := VerifyTOTP(u.TOTPSecret, code, now)
		if !ok || step <= u.lastStep {
			return fail()
		}
		u.lastStep = step
	}
	delete(s.fails, ip)
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	sess := &Session{Token: hashToken(token), User: username, IP: ip, Agent: agent, Created: now.UTC(), Expires: now.Add(ttl).UTC()}
	s.sessions[sess.Token] = sess
	_ = s.saveSessionsLocked()
	return token, sess, nil
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func (s *Store) Session(token string) (*Session, bool) {
	if token == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.refreshLocked(false)
	x, ok := s.sessions[hashToken(token)]
	if !ok {
		return nil, false
	}
	if time.Now().After(x.Expires) {
		delete(s.sessions, x.Token)
		_ = s.saveSessionsLocked()
		return nil, false
	}
	cp := *x
	return &cp, true
}

func (s *Store) Logout(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, hashToken(token))
	_ = s.saveSessionsLocked()
}

// RevokeAll removes every session for every user.
func (s *Store) RevokeAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = map[string]*Session{}
	return s.saveSessionsLocked()
}
