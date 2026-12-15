package remora

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const maxRelayBytes = 32 << 20

type relay struct {
	config
	mu               sync.Mutex
	browser          *websocket.Conn
	extensionVersion string
	canReload        bool
	connection       uint64
	pending          map[uint64]chan json.RawMessage
	seq              uint64
	readTimeout      time.Duration
}

func (r *relay) status() object {
	r.mu.Lock()
	defer r.mu.Unlock()
	status := object{"ok": true, "port": r.Port, "connected": r.browser != nil, "serviceVersion": Version}
	if r.browser != nil {
		status["extensionVersion"] = r.extensionVersion
		status["connection"] = r.connection
		status["canReload"] = r.canReload
		if r.extensionVersion != Version {
			status["next"] = "Run remora setup, then reload Remora in chrome://extensions"
			if r.canReload {
				status["next"] = "Run remora setup, then remora reload-extension"
			}
		}
	}
	return status
}

var extensionOrigin = regexp.MustCompile(`^chrome-extension://[a-p]{32}$`)

func proof(key, message string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(message))
	return hex.EncodeToString(m.Sum(nil))
}

// Each side proves it knows the pairing key without sending it over the socket.
func (r *relay) connect(w http.ResponseWriter, req *http.Request) {
	origin := req.Header.Get("Origin")
	if !extensionOrigin.MatchString(origin) {
		http.Error(w, "Forbidden", 403)
		return
	}
	ws, err := websocket.Accept(w, req, &websocket.AcceptOptions{OriginPatterns: []string{origin}})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return
	}
	challenge := hex.EncodeToString(nonce)
	hello := object{"challenge": challenge, "proof": proof(r.BrowserKey, "server:"+req.URL.Query().Get("nonce"))}
	if wsjson.Write(ctx, ws, hello) != nil {
		return
	}
	var auth struct {
		Proof, Version string
		CanReload      bool
	}
	if wsjson.Read(ctx, ws, &auth) != nil || !hmac.Equal([]byte(auth.Proof), []byte(proof(r.BrowserKey, "browser:"+challenge))) {
		return
	}
	cancel()
	ws.SetReadLimit(maxRelayBytes)
	r.mu.Lock()
	if r.browser != nil {
		r.mu.Unlock()
		return
	}
	r.browser = ws
	r.extensionVersion = auth.Version
	r.canReload = auth.CanReload
	r.connection++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.browser = nil
		for id, ch := range r.pending {
			close(ch)
			delete(r.pending, id)
		}
	}()
	for {
		var reply struct {
			ID     uint64          `json:"id"`
			Result json.RawMessage `json:"result"`
		}
		// The worker sends a heartbeat every 20s, including during long commands.
		readCtx, done := context.WithTimeout(req.Context(), r.readTimeout)
		err := wsjson.Read(readCtx, ws, &reply)
		done()
		if err != nil {
			return
		}
		if reply.ID == 0 {
			continue
		} // worker heartbeat
		r.mu.Lock()
		if ch := r.pending[reply.ID]; ch != nil {
			ch <- reply.Result
			delete(r.pending, reply.ID)
		}
		r.mu.Unlock()
	}
}

func relayTimeout(budgetMs int) time.Duration {
	return time.Duration(min(140000, max(50000, budgetMs)))*time.Millisecond + 10*time.Second
}

func (r *relay) run(ctx context.Context, task json.RawMessage) (json.RawMessage, error) {
	var header struct {
		Op       string
		BudgetMs int
	}
	if err := json.Unmarshal(task, &header); err != nil {
		return nil, err
	}
	r.mu.Lock()
	ws := r.browser
	if ws == nil {
		r.mu.Unlock()
		return nil, errors.New("Click the Remora extension in Chrome to connect")
	}
	// Older workers ignore unknown fields such as a named tab and may act on the active tab.
	if r.extensionVersion != Version {
		if !r.canReload || header.Op != "reloadExtension" {
			r.mu.Unlock()
			return nil, errors.New("Extension version mismatch. Run remora status for upgrade instructions")
		}
	}
	r.seq++
	id := r.seq
	reply := make(chan json.RawMessage, 1)
	r.pending[id] = reply
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.pending, id); r.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(ctx, relayTimeout(header.BudgetMs))
	defer cancel()
	// Unmarshal above already validated the complete task, including large base64 uploads.
	frame := fmt.Appendf(make([]byte, 0, len(task)+40), `{"id":%d,"task":`, id)
	frame = append(frame, task...)
	if err := ws.Write(ctx, websocket.MessageText, append(frame, '}')); err != nil {
		return nil, err
	}
	select {
	case data, ok := <-reply:
		if !ok {
			return nil, errors.New("Chrome disconnected. Check page state before retrying")
		}
		return data, nil
	case <-ctx.Done():
		return nil, errors.New("No response. Check page state before retrying")
	}
}

func serve() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", cfg.addr())
	if err != nil {
		return err
	}
	r := &relay{config: cfg, pending: make(map[uint64]chan json.RawMessage), readTimeout: 60 * time.Second}
	stopped := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /browser", r.connect)
	mux.HandleFunc("POST /", func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Origin") != "" || !hmac.Equal([]byte(req.Header.Get("Authorization")), []byte("Bearer "+cfg.Key)) {
			http.Error(w, "Forbidden", 403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		out := json.NewEncoder(w)
		switch req.URL.Path {
		case "/status":
			out.Encode(r.status())
		case "/stop":
			// Release the port before acknowledging stop, but let the reply flush before exit.
			if listener.Close() == nil {
				defer close(stopped)
			}
			const reply = `{"ok":true,"stopped":true}`
			w.Header().Set("Connection", "close")
			w.Header().Set("Content-Length", strconv.Itoa(len(reply)))
			io.WriteString(w, reply)
			w.(http.Flusher).Flush()
		case "/run":
			task, err := io.ReadAll(http.MaxBytesReader(w, req.Body, maxRelayBytes))
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "Task exceeds 32 MiB", http.StatusRequestEntityTooLarge)
				return
			}
			if err != nil {
				http.Error(w, "Invalid JSON", 400)
				return
			}
			data, err := r.run(req.Context(), task)
			var syntax *json.SyntaxError
			if errors.As(err, &syntax) {
				http.Error(w, "Invalid JSON", 400)
				return
			}
			if err != nil {
				out.Encode(failure(err))
				return
			}
			w.Write(data)
		default:
			http.NotFound(w, req)
		}
	})
	json.NewEncoder(os.Stdout).Encode(r.status())
	os.Stdout.Close()
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := srv.Serve(listener); !errors.Is(err, net.ErrClosed) {
		return err
	}
	<-stopped
	return nil
}
