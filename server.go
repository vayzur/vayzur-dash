package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	texttemplate "text/template"
	"time"

	"golang.org/x/time/rate"
)

const (
	MB = 1000 * 1000
	GB = 1000 * 1000 * 1000

	cookieName = "vayzur_session"
	sessionTTL = 30 * 24 * time.Hour
)

// Node names go into a control plane URL, so only allow plain names.
var nodeNameRe = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

type Server struct {
	cfg     *Config
	store   *Store
	client  *Client
	pages   map[string]*template.Template
	configs *texttemplate.Template

	mu       sync.Mutex
	limiters map[string]map[string]*rate.Limiter
}

type indexData struct {
	Nodes []*Node
	Error string
}

type usageData struct {
	Peer  *Peer
	Error string
}

type loginData struct {
	Error string
}

type accountData struct {
	Account string
}

type configData struct {
	User *User
	Node *Node
}

func NewServer(cfg *Config, store *Store, client *Client) (*Server, error) {
	pages := map[string]*template.Template{}
	for _, name := range []string{"index.html", "usage.html", "login.html", "account.html", "limit.html"} {
		page, err := template.ParseFS(htmlFS, "html/layout.html", "html/"+name)
		if err != nil {
			return nil, err
		}
		pages[name] = page
	}

	configs, err := texttemplate.ParseFS(confFS, "conf/*.conf")
	if err != nil {
		return nil, err
	}

	return &Server{
		cfg:      cfg,
		store:    store,
		client:   client,
		pages:    pages,
		configs:  configs,
		limiters: map[string]map[string]*rate.Limiter{},
	}, nil
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", s.auth(s.index))
	mux.HandleFunc("GET /usage", s.auth(s.usage))
	mux.HandleFunc("GET /config/{name}", s.auth(s.config))
	mux.HandleFunc("GET /login", s.loginPage)
	mux.Handle("POST /login", s.limit("login", rate.Every(12*time.Second), 5)(http.HandlerFunc(s.login)))
	mux.Handle("POST /register", s.limit("register", rate.Every(24*time.Hour), 1)(http.HandlerFunc(s.register)))
	mux.HandleFunc("POST /logout", s.logout)
	mux.Handle("GET /static/", http.FileServerFS(staticFS))

	return mux
}

// Pages

func (s *Server) index(w http.ResponseWriter, r *http.Request, user *User) {
	nodes, err := s.client.GetNodes(r.Context())
	if err != nil {
		log.Println("get nodes:", err)
		s.render(w, "index.html", http.StatusBadGateway, indexData{Error: "Nodes are not available right now. Try again soon."})
		return
	}
	s.render(w, "index.html", http.StatusOK, indexData{Nodes: nodes})
}

func (s *Server) usage(w http.ResponseWriter, r *http.Request, user *User) {
	if user.PeerID == "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	peer, err := s.client.GetPeer(r.Context(), user.PeerID)
	if err != nil {
		log.Println("get peer:", err)
		s.render(w, "usage.html", http.StatusBadGateway, usageData{Error: "Usage is not available right now. Try again soon."})
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	s.render(w, "usage.html", http.StatusOK, usageData{Peer: peer})
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, "login.html", http.StatusOK, loginData{})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	account := digits(r.FormValue("account"))
	if len(account) != 16 {
		s.render(w, "login.html", http.StatusBadRequest, loginData{Error: "The account number has 16 digits."})
		return
	}

	user, err := s.store.GetUserByAccountHash(r.Context(), s.hash(account))
	if errors.Is(err, ErrUserNotFound) {
		s.render(w, "login.html", http.StatusUnauthorized, loginData{Error: "Account not found."})
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}

	if err := s.startSession(w, r, user.ID); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	account, err := newAccountNumber()
	if err != nil {
		s.fail(w, err)
		return
	}

	// An empty peer is enough, the control plane fills it.
	peer, err := s.client.CreatePeer(r.Context(), &Peer{
		Max:    1 * GB,
		Expire: time.Now().AddDate(0, 0, 3).Unix(),
	})
	if err != nil {
		log.Println("create peer:", err)
		s.render(w, "login.html", http.StatusBadGateway, loginData{Error: "Could not create the account. Try again."})
		return
	}

	userID, err := s.store.CreateUser(r.Context(), s.hash(account), peer)
	if err != nil {
		// Do not leave an orphan peer on the control plane.
		if derr := s.client.DeletePeer(r.Context(), peer.ID); derr != nil {
			log.Println("delete peer:", derr)
		}
		s.fail(w, err)
		return
	}

	// If the session fails the user can still log in with the number.
	if err := s.startSession(w, r, userID); err != nil {
		log.Println("start session:", err)
	}

	w.Header().Set("Cache-Control", "no-store")
	s.render(w, "account.html", http.StatusOK, accountData{Account: account})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(cookieName); err == nil {
		if err := s.store.DeleteSession(r.Context(), s.hash(cookie.Value)); err != nil {
			log.Println("delete session:", err)
		}
	}
	cookie := newCookie(r, "")
	cookie.MaxAge = -1
	http.SetCookie(w, cookie)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// Config download: /config/{name}?obfs=false|true

func (s *Server) config(w http.ResponseWriter, r *http.Request, user *User) {
	name := r.PathValue("name")
	if !nodeNameRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	if user.PeerID == "" {
		http.Error(w, "no peer", http.StatusForbidden)
		return
	}

	node, err := s.client.GetNode(r.Context(), name)
	if errors.Is(err, ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Println("get node:", err)
		http.Error(w, "control plane error", http.StatusBadGateway)
		return
	}

	templateName, fileName := "wireguard.conf", name+".conf"
	if r.URL.Query().Get("obfs") == "true" {
		templateName, fileName = "amneziawg.conf", name+"-obfs.conf"
	}

	var buf bytes.Buffer
	if err := s.configs.ExecuteTemplate(&buf, templateName, configData{User: user, Node: node}); err != nil {
		s.fail(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
	w.Header().Set("Cache-Control", "no-store")
	buf.WriteTo(w)
}

// Middleware and helpers

func (s *Server) auth(next func(http.ResponseWriter, *http.Request, *User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		user, err := s.store.GetUserBySession(r.Context(), s.hash(cookie.Value))
		if errors.Is(err, ErrUserNotFound) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if err != nil {
			s.fail(w, err)
			return
		}

		next(w, r, user)
	}
}

func (s *Server) limit(endpoint string, r rate.Limit, b int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			// Real IP. The reverse proxy (Caddy, nginx, Traefik...) must overwrite X-Real-IP
			// with the real client IP. We only believe it when the direct peer is local or
			// private, so nobody can fake it by connecting to vayzur-dash directly.
			ip := req.RemoteAddr
			if host, _, err := net.SplitHostPort(ip); err == nil {
				ip = host
			}
			if header := req.Header.Get("X-Real-IP"); header != "" {
				if peer, err := netip.ParseAddr(ip); err == nil && (peer.Unmap().IsLoopback() || peer.Unmap().IsPrivate()) {
					ip = header
				}
			}

			s.mu.Lock()
			limiters, ok := s.limiters[endpoint]
			if !ok {
				limiters = make(map[string]*rate.Limiter)
				s.limiters[endpoint] = limiters
			}
			for key, l := range limiters { // forget idle IPs
				if l.Tokens() >= float64(b) {
					delete(limiters, key)
				}
			}
			limiter, ok := limiters[ip]
			if !ok {
				limiter = rate.NewLimiter(r, b)
				limiters[ip] = limiter
			}
			allowed := limiter.Allow() // inside the lock
			s.mu.Unlock()

			if !allowed {
				s.render(w, "limit.html", http.StatusTooManyRequests, nil)
				return
			}
			next.ServeHTTP(w, req)
		})
	}
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)

	expiresAt := time.Now().Add(sessionTTL)
	if err := s.store.CreateSession(r.Context(), s.hash(token), userID, expiresAt); err != nil {
		return err
	}

	cookie := newCookie(r, token)
	cookie.Expires = expiresAt
	http.SetCookie(w, cookie)
	return nil
}

func (s *Server) render(w http.ResponseWriter, name string, status int, data any) {
	var buf bytes.Buffer
	if err := s.pages[name].ExecuteTemplate(&buf, "layout.html", data); err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	log.Println("error:", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// hash is HMAC-SHA256 with VAYZUR_DASH_SECRET. It is stable, so we can look a user
// up by the hash of the account number. A stolen db file is not enough to guess numbers.
func (s *Server) hash(value string) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.Secret))
	mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

// 16 random digits, like "0000000000000000". Shown to the user without spaces.
func newAccountNumber() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1e16))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%016d", n.Int64()), nil
}

// digits drops everything that is not 0-9, so "0000 0000 0000 0000" works too.
func digits(value string) string {
	var b strings.Builder
	for _, c := range value {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func newCookie(r *http.Request, value string) *http.Cookie {
	return &http.Cookie{
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
	}
}
