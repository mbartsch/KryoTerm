package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web/*
var assets embed.FS

const outputLimit = 1024 * 1024

type session struct {
	info      sessionInfo
	mu        sync.Mutex
	inputMu   sync.Mutex
	cancel    context.CancelFunc
	input     io.WriteCloser
	output    []byte
	offset    int64
	closed    bool
	local     bool
	reconnect sessionOptions
	// subscribers receive output as it arrives (sessionConn).
	subscribers map[*sessionConn]struct{}
	done        chan struct{} // closed after session shutdown and its final log write
	// sshProbe holds `ssh -G` arguments that resolve the host and jump hosts
	// an interactive SSH session connects to; nil for other sessions. It is
	// set before the session is published and never changes.
	sshProbe []string
}

type sessionInfo struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	Latin1           bool   `json:"latin1"`
	SkipCloseConfirm bool   `json:"skip_close_confirm"`
	Interactive      bool   `json:"interactive"`
}

type sessionOptions struct {
	Destination      string `json:"destination"`
	Protocol         string `json:"protocol"`
	Address          string `json:"address"`
	Port             uint16 `json:"port"`
	Baud             int    `json:"baud"`
	HostID           string `json:"host_id"`
	RuleID           string `json:"rule_id"`
	SFTP             bool   `json:"sftp"`
	title            string
	startup          string
	sshArgs          []string
	credentials      [3]string
	workspaceKeys    []KnownHost
	serial           serialConfig
	termType         string
	latin1           bool
	skipCloseConfirm bool
	localShell       string
	keyPath          string
}

var destinationPattern = regexp.MustCompile(`^([[:alnum:]_][[:alnum:]_.-]*@)?([[:alnum:]_][[:alnum:]_.-]*|\[[[:xdigit:]:.]+\])$`)

func (options sessionOptions) command() (string, []string, error) {
	if options.Destination != "" {
		if len(options.Destination) > 320 || !destinationPattern.MatchString(options.Destination) {
			return "", nil, fmt.Errorf("enter an SSH host, config alias, or user@host")
		}
		program := "ssh"
		batch := "yes"
		if options.credentials != [3]string{} {
			batch = "no"
		}
		args := []string{"-o", "BatchMode=" + batch, "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10"}
		switch {
		case options.SFTP:
			program = "sftp"
			args = append(args, "-b", "-", "-o", "ClearAllForwardings=yes")
		case options.RuleID != "":
			args = append(args, "-N", "-o", "ExitOnForwardFailure=yes")
		default:
			args = append(args, "-tt", "-e", "none", "-o", "ClearAllForwardings=yes")
		}
		return program, append(append(args, options.sshArgs...), "--", options.Destination), nil
	}
	if options.localShell != "" {
		return options.localShell, nil, nil
	}
	if runtime.GOOS == "windows" {
		return "cmd.exe", []string{"/D", "/Q"}, nil
	}
	return "/bin/sh", []string{"-i"}, nil
}

func (s *session) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.output = append(s.output, p...)
	if excess := len(s.output) - outputLimit; excess > 0 {
		copy(s.output, s.output[excess:])
		s.output = s.output[:outputLimit]
		s.offset += int64(excess)
	}
	for conn := range s.subscribers {
		conn.push(p)
	}
	return len(p), nil
}

type workspace struct {
	ctx      context.Context
	mu       sync.Mutex
	sessions map[string]*session
	store    *Store
	pending  int
}

func processCommand(ctx context.Context, program string, args []string, options sessionOptions) (*exec.Cmd, func(), error) {
	var removeKeys func()
	if len(options.workspaceKeys) != 0 && options.Destination != "" {
		path, cleanup, err := knownHostsFile(options.workspaceKeys)
		if err != nil {
			return nil, nil, err
		}
		removeKeys = cleanup
		value := "UserKnownHostsFile=\"" + strings.ReplaceAll(path, "\\", "/") + "\""
		if options.hasPinnedHost() {
			args = append([]string{"-o", "GlobalKnownHostsFile=none"}, args...)
		} else {
			value += " ~/.ssh/known_hosts ~/.ssh/known_hosts2"
		}
		args = append([]string{"-o", value}, args...)
	}
	cleanup := func() {
		if removeKeys != nil {
			removeKeys()
		}
	}
	cmd := hideConsoleWindow(exec.CommandContext(ctx, program, args...))
	if options.credentials != [3]string{} {
		executable, err := os.Executable()
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		cmd.Env = append(os.Environ(),
			"SSH_ASKPASS="+executable, "SSH_ASKPASS_REQUIRE=force", "DISPLAY=kryoterm-local",
			"KRYOTERM_ASKPASS_HOST="+options.credentials[0],
			"KRYOTERM_ASKPASS_IDENTITY="+options.credentials[1],
			"KRYOTERM_ASKPASS_KEY="+options.credentials[2],
			"KRYOTERM_ASKPASS_DESTINATION="+options.Destination,
			"KRYOTERM_ASKPASS_KEY_PATH="+options.keyPath,
		)
	} else if options.Destination != "" {
		cmd.Env = append(os.Environ(), "SSH_ASKPASS_REQUIRE=never")
	}
	if options.termType != "" {
		cmd.Env = append(cmd.Environ(), "TERM="+options.termType)
	}
	if dir, err := os.UserHomeDir(); err == nil {
		cmd.Dir = dir
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd, cleanup, nil
}

func openProcess(ctx context.Context, program string, args []string, options sessionOptions, output io.Writer) (io.WriteCloser, func() error, error) {
	cmd, cleanup, err := processCommand(ctx, program, args, options)
	if err != nil {
		return nil, nil, err
	}
	if options.Destination != "" && !options.SFTP && options.RuleID == "" {
		input, wait, ptyErr := openPTYWithEnv(ctx, cmd.Path, cmd.Args[1:], cmd.Environ(), cmd.Dir, output)
		if ptyErr == nil {
			return input, func() error { defer cleanup(); return wait() }, nil
		}
		if !errors.Is(ptyErr, errPTYUnavailable) {
			cleanup()
			return nil, nil, ptyErr
		}
	}
	cmd.Stdout, cmd.Stderr = output, output
	input, err := cmd.StdinPipe()
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		cleanup()
		return nil, nil, err
	}
	return input, func() error { defer cleanup(); return cmd.Wait() }, nil
}

func (w *workspace) create(options, request sessionOptions) (sessionInfo, error) {
	w.mu.Lock()
	if len(w.sessions)+w.pending >= 24 {
		w.mu.Unlock()
		return sessionInfo{}, fmt.Errorf("session limit reached")
	}
	w.pending++
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.pending--
		w.mu.Unlock()
	}()
	var key [16]byte
	if _, err := rand.Read(key[:]); err != nil {
		return sessionInfo{}, err
	}
	id := hex.EncodeToString(key[:])
	ctx, cancel := context.WithCancel(w.ctx)
	title := options.title
	if title == "" {
		title = options.Destination
	}
	if title == "" {
		title = options.Address
	}
	if title == "" {
		title = "Local shell"
	}
	s := &session{info: sessionInfo{ID: id, Title: title, Latin1: options.latin1, SkipCloseConfirm: options.skipCloseConfirm}, cancel: cancel, local: options.Protocol == "" && options.Destination == "", reconnect: request, done: make(chan struct{})}
	s.info.Interactive = options.Protocol == "telnet" || options.Protocol == "serial" || (options.Destination != "" && !options.SFTP && options.RuleID == "")
	if options.Destination != "" && options.Protocol != "telnet" && options.Protocol != "serial" && !options.SFTP {
		s.sshProbe = append(append([]string{"-G"}, options.sshArgs...), "--", options.Destination)
	}
	var wait func() error
	var err error
	switch options.Protocol {
	case "telnet":
		address := net.JoinHostPort(strings.Trim(options.Address, "[]"), strconv.Itoa(int(options.Port)))
		password, _ := getCredential(options.credentials[0])
		s.input, wait, err = openTelnetWithOptions(ctx, address, s, telnetOptions{TerminalType: options.termType, Rows: 24, Cols: 80, Password: password})
	case "serial":
		s.input, wait, err = openSerialWithConfig(ctx, options.serial, s)
	default:
		var program string
		var args []string
		program, args, err = options.command()
		if err == nil {
			if s.local {
				dir, _ := os.UserHomeDir()
				s.input, wait, err = openPTYWithEnv(ctx, program, args, append(os.Environ(), "TERM="+options.termType), dir, s)
				s.info.Interactive = err == nil
			}
			if !s.local || errors.Is(err, errPTYUnavailable) {
				s.input, wait, err = openProcess(ctx, program, args, options, s)
			}
		}
	}
	if err != nil {
		cancel()
		return sessionInfo{}, err
	}
	w.mu.Lock()
	w.sessions[id] = s
	w.mu.Unlock()
	started := time.Now().Format(time.RFC3339)
	go func() {
		defer close(s.done)
		err := wait()
		result := "Closed"
		if err != nil && ctx.Err() == nil {
			result = err.Error()
			fmt.Fprintln(s, "\nConnection ended:", result)
		}
		s.mu.Lock()
		s.closed = true
		for conn := range s.subscribers {
			conn.finish()
		}
		s.subscribers = nil
		s.mu.Unlock()
		cancel()
		if w.store != nil {
			if err := w.store.AddLog(LogEntry{ID: id, Title: title, Target: options.Destination, Started: started, Ended: time.Now().Format(time.RFC3339), Result: result}); err != nil {
				log.Print(err)
			}
		}
	}()
	if options.startup != "" {
		go func() {
			s.inputMu.Lock()
			defer s.inputMu.Unlock()
			script := strings.ReplaceAll(options.startup, "\r\n", "\n")
			enter := "\n"
			if s.info.Interactive {
				enter = "\r"
				script = strings.ReplaceAll(script, "\n", enter)
			}
			_, _ = io.WriteString(s.input, script+enter)
		}()
	}
	return s.info, nil
}

func respond(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (w *workspace) handler(origin string) http.Handler {
	mux := http.NewServeMux()
	files, _ := fs.Sub(assets, "web")
	static := http.FileServer(http.FS(files))
	mux.Handle("GET /{$}", static)
	mux.Handle("GET /style.css", static)
	mux.Handle("GET /workspace.js", static)
	mux.Handle("GET /vendor/{asset}", static)
	mux.Handle("GET /files.js", static)
	w.registerStoreRoutes(mux)
	w.registerFilesRoutes(mux)
	mux.HandleFunc("POST /api/sessions/{id}/reconnect", func(rw http.ResponseWriter, r *http.Request) {
		info, err := w.reconnectSession(r.PathValue("id"))
		if err != nil {
			writeServiceError(rw, r, err, http.StatusServiceUnavailable)
			return
		}
		respond(rw, info)
	})
	mux.HandleFunc("POST /api/sessions/{id}/resize", func(rw http.ResponseWriter, r *http.Request) {
		var size struct {
			Rows uint16
			Cols uint16
		}
		if err := decodeBody(rw, r, &size); err != nil || size.Rows == 0 || size.Cols == 0 {
			http.Error(rw, "Invalid terminal dimensions", http.StatusBadRequest)
			return
		}
		if err := w.resizeSession(r.PathValue("id"), size.Rows, size.Cols); err != nil {
			writeServiceError(rw, r, err, http.StatusConflict)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/sessions", func(rw http.ResponseWriter, r *http.Request) {
		respond(rw, w.listSessions())
	})
	mux.HandleFunc("POST /api/sessions", func(rw http.ResponseWriter, r *http.Request) {
		var options sessionOptions
		decoder := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&options); (err != nil && err != io.EOF) || (err == nil && decoder.Decode(new(any)) != io.EOF) {
			http.Error(rw, "Invalid session request", http.StatusBadRequest)
			return
		}
		info, err := w.createSession(options)
		if err != nil {
			writeServiceError(rw, r, err, http.StatusServiceUnavailable)
			return
		}
		respond(rw, info)
	})
	mux.HandleFunc("/api/sessions/{id}", func(rw http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		switch r.Method {
		case http.MethodGet:
			after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
			chunk, err := w.readSession(id, after)
			if err != nil {
				writeServiceError(rw, r, err, http.StatusNotFound)
				return
			}
			respond(rw, chunk)
		case http.MethodPost:
			s := w.lookup(id)
			if s == nil {
				http.NotFound(rw, r)
				return
			}
			data, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, 65536))
			if err != nil {
				http.Error(rw, "Input exceeds 64 KiB", http.StatusBadRequest)
				return
			}
			if err := s.writeInput(data); err != nil {
				writeServiceError(rw, r, err, http.StatusConflict)
				return
			}
			rw.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			if err := w.closeSession(id); err != nil {
				writeServiceError(rw, r, err, http.StatusNotFound)
				return
			}
			rw.WriteHeader(http.StatusNoContent)
		default:
			if w.lookup(id) == nil {
				http.NotFound(rw, r)
				return
			}
			rw.Header().Set("Allow", "GET, POST, DELETE")
			http.Error(rw, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if "http://"+r.Host != origin {
			http.Error(rw, "Invalid host", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") &&
			(r.Header.Get("X-KryoTerm") != "workspace" ||
				(r.Header.Get("Origin") != "" && r.Header.Get("Origin") != origin)) {
			http.Error(rw, "Invalid workspace request", http.StatusForbidden)
			return
		}
		rw.Header().Set("Cache-Control", "no-store")
		rw.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(rw, r)
	})
}

func openBrowser(address string) error {
	var program string
	var args []string
	switch runtime.GOOS {
	case "windows":
		program, args = "rundll32.exe", []string{"url.dll,FileProtocolHandler", address}
	case "darwin":
		program, args = "open", []string{address}
	default:
		program, args = "xdg-open", []string{address}
	}
	return exec.Command(program, args...).Run()
}

func main() {
	if runAskpass() {
		return
	}
	web := flag.Bool("web", false, "serve the browser interface on a loopback address instead of opening the native window")
	noBrowser := flag.Bool("no-browser", false, "with --web, start without opening the default browser")
	foreground := flag.Bool("foreground", false, "keep the terminal the app was started from until the app quits")
	flag.Parse()
	// The window runs in a process of its own, and the shell's prompt comes back.
	if !*web && !*foreground && detach(os.Args[1:]) {
		return
	}
	if *web {
		attachParentConsole()
		log.SetOutput(os.Stderr)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	store, err := openWorkspaceStore()
	if err != nil {
		if !*web {
			reportStartupError("KryoTerm could not open its saved data", err)
		}
		log.Fatal(err)
	}
	w := &workspace{ctx: ctx, sessions: make(map[string]*session), store: store}
	if !*web {
		if err := runNative(w, stop); err != nil {
			showFatalError("KryoTerm could not start", err.Error())
			log.Fatal(err)
		}
		return
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	origin := "http://" + listener.Addr().String()
	server := &http.Server{Handler: w.handler(origin), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	fmt.Println("Open", origin)
	if !*noBrowser {
		go func() {
			if err := openBrowser(origin); err != nil {
				log.Printf("Could not open the default browser. Open %s manually.", origin)
			}
		}()
	}
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
