package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
)

func sshDestination(username, address string) string {
	if strings.Contains(address, ":") && !strings.HasPrefix(address, "[") {
		address = "[" + address + "]"
	}
	if username == "" {
		return address
	}
	return username + "@" + address
}

func (w *workspace) prepareSession(options *sessionOptions) error {
	settings := DefaultSettings()
	if w.store != nil {
		data := w.store.Snapshot()
		settings = data.Settings
		options.workspaceKeys = data.KnownHosts
	}
	options.termType = settings.TermType
	options.localShell = settings.LocalShell
	options.skipCloseConfirm = settings.SkipCloseConfirm
	if options.RuleID != "" || options.HostID != "" {
		if w.store == nil {
			return fmt.Errorf("saved profiles are unavailable")
		}
		data := w.store.Snapshot()
		var rule *Rule
		for _, candidate := range data.Rules {
			if options.RuleID == candidate.ID {
				rule = &candidate
				options.HostID = rule.HostID
				break
			}
		}
		if options.RuleID != "" && rule == nil {
			return fmt.Errorf("forwarding rule not found")
		}
		host, ok := w.store.Host(options.HostID)
		if !ok {
			return fmt.Errorf("saved host not found")
		}
		options.title = host.Label
		options.Address = host.Address
		options.Port = host.Port
		options.Protocol = strings.ToLower(string(host.Protocol))
		options.latin1 = host.Latin1
		options.skipCloseConfirm = host.SkipCloseConfirm
		if host.TermType != "" {
			options.termType = host.TermType
		}
		options.credentials[0] = host.ID
		if options.Protocol == "" {
			options.Protocol = "ssh"
		}
		if (rule != nil || options.SFTP) && options.Protocol != "ssh" {
			return fmt.Errorf("file transfers and forwarding require an SSH host")
		}
		if options.Protocol == "ssh" {
			username, keyID := host.Username, host.KeyID
			if host.IdentityID != nil {
				for _, identity := range data.Identities {
					if identity.ID == *host.IdentityID {
						if username == "" {
							username = identity.Username
						}
						if keyID == nil {
							keyID = identity.KeyID
						}
						options.credentials[1] = identity.ID
						break
					}
				}
			}
			options.Destination = sshDestination(username, host.Address)
			if keyID != nil {
				path, err := w.store.KeyPath(*keyID)
				if err != nil {
					return err
				}
				// Repairs key files saved with an inherited ACL, which Windows OpenSSH rejects.
				_ = restrictToOwner(path)
				options.sshArgs = append(options.sshArgs, "-i", path)
				options.keyPath = path
				options.credentials[2] = *keyID
			}
			if host.JumpID != nil {
				jumps, err := w.jumpChain(host.ID, *host.JumpID)
				if err != nil {
					return err
				}
				options.sshArgs = append(options.sshArgs, "-J", jumps)
			}
			if host.StartupSnippet != nil && !options.SFTP && rule == nil {
				for _, snippet := range data.Snippets {
					if snippet.ID == *host.StartupSnippet {
						options.startup = snippet.Script
						break
					}
				}
			}
			if options.title == "" {
				options.title = options.Destination
			}
			if options.SFTP {
				options.title = "SFTP · " + options.title
			}
			if rule != nil {
				args, err := forwardingArgs(*rule)
				if err != nil {
					return err
				}
				options.sshArgs = append(options.sshArgs, args...)
				if rule.Label != "" {
					options.title = rule.Label
				}
				options.title = "Forward · " + options.title
			}
		}
	}
	switch options.Protocol {
	case "", "ssh":
		if options.Protocol == "ssh" && options.Destination == "" {
			options.Destination = options.Address
			if options.Destination == "" {
				return fmt.Errorf("enter an SSH host")
			}
		}
		if options.Port != 0 && options.Destination != "" {
			options.sshArgs = append(options.sshArgs, "-o", fmt.Sprintf("Port=%d", options.Port))
		}
		if options.SFTP && options.Destination == "" {
			return fmt.Errorf("enter an SSH host for SFTP")
		}
		if options.Destination != "" && settings.KeepaliveSecs > 0 {
			options.sshArgs = append(options.sshArgs, "-o", fmt.Sprintf("ServerAliveInterval=%d", settings.KeepaliveSecs))
		}
		for index, id := range options.credentials {
			if id != "" {
				if value, err := getCredential(id); err != nil || value == "" {
					options.credentials[index] = ""
				}
			}
		}
		_, _, err := options.command()
		return err
	case "telnet":
		if options.Port == 0 {
			options.Port = 23
		}
		if options.Address == "" || strings.ContainsAny(options.Address, " \r\n\t") {
			return fmt.Errorf("enter a Telnet hostname or IP address")
		}
	case "serial":
		if options.Baud == 0 {
			options.Baud = int(settings.Serial.Baud)
		}
		if options.Address == "" {
			options.Address = settings.Serial.Path
		}
		if options.Address == "" || options.Baud < 1 {
			return fmt.Errorf("enter a serial device and baud rate")
		}
		options.serial = serialConfig{Device: options.Address, Baud: options.Baud, DataBits: int(settings.Serial.DataBits), StopBits: int(settings.Serial.StopBits), Parity: settings.Serial.Parity, Flow: settings.Serial.Flow}
		options.latin1 = settings.Serial.Latin1
	default:
		return fmt.Errorf("unknown connection protocol")
	}
	return nil
}

func knownHostsFile(keys []KnownHost) (string, func(), error) {
	file, err := os.CreateTemp("", "kryoterm-known-hosts-*")
	if err != nil {
		return "", nil, err
	}
	path := file.Name()
	cleanup := func() { _ = os.Remove(path) }
	for _, key := range keys {
		host := strings.Trim(key.Host, "[]")
		parts := strings.Fields(key.Key)
		if !validForwardHost(host) || len(parts) < 2 {
			continue
		}
		if _, err := base64.StdEncoding.DecodeString(parts[1]); err != nil {
			continue
		}
		if port := key.Port; port != 0 && port != 22 {
			host = "[" + host + "]:" + strconv.Itoa(int(port))
		}
		if _, err := fmt.Fprintln(file, host, parts[0], parts[1]); err != nil {
			_ = file.Close()
			cleanup()
			return "", nil, err
		}
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}

func (options sessionOptions) hasPinnedHost() bool {
	host := options.Destination
	if _, address, found := strings.Cut(host, "@"); found {
		host = address
	}
	host = strings.Trim(host, "[]")
	port := options.Port
	if port == 0 {
		port = 22
	}
	for _, key := range options.workspaceKeys {
		keyPort := key.Port
		if keyPort == 0 {
			keyPort = 22
		}
		if keyPort == port && strings.EqualFold(strings.Trim(key.Host, "[]"), host) {
			return true
		}
	}
	return false
}

func runAskpass() bool {
	host := os.Getenv("KRYOTERM_ASKPASS_HOST")
	identity := os.Getenv("KRYOTERM_ASKPASS_IDENTITY")
	key := os.Getenv("KRYOTERM_ASKPASS_KEY")
	if host == "" && identity == "" && key == "" {
		return false
	}
	if len(os.Args) != 2 {
		os.Exit(1)
	}
	originalPrompt := strings.TrimSpace(os.Args[1])
	prompt := strings.ToLower(originalPrompt)
	var ids []string
	keyPath := os.Getenv("KRYOTERM_ASKPASS_KEY_PATH")
	destination := strings.ToLower(os.Getenv("KRYOTERM_ASKPASS_DESTINATION"))
	user, address, explicitUser := strings.Cut(destination, "@")
	if !explicitUser {
		address = user
	}
	askedFor, passwordPrompt := strings.CutSuffix(prompt, "'s password:")
	askedUser, askedHost, hasUser := strings.Cut(askedFor, "@")
	if keyPath != "" && strings.HasPrefix(originalPrompt, "Enter passphrase for key '") &&
		strings.HasSuffix(originalPrompt, "'"+keyPath+"':") {
		ids = []string{key}
	} else if passwordPrompt && hasUser && askedHost == strings.Trim(address, "[]") && (!explicitUser || askedUser == user) {
		ids = []string{host, identity}
	}
	for _, id := range ids {
		if id != "" {
			if secret, err := getCredential(id); err == nil && secret != "" {
				fmt.Println(secret)
				return true
			}
		}
	}
	os.Exit(1)
	return true
}
func (w *workspace) jumpChain(origin, id string) (string, error) {
	visited := map[string]bool{origin: true}
	var chain []string
	for id != "" {
		if visited[id] || len(chain) >= 16 {
			return "", fmt.Errorf("invalid jump host chain")
		}
		visited[id] = true
		host, ok := w.store.Host(id)
		if !ok || host.Protocol != ProtocolSSH {
			return "", fmt.Errorf("SSH jump host not found")
		}
		target := sshDestination(host.Username, host.Address)
		if !destinationPattern.MatchString(target) {
			return "", fmt.Errorf("invalid jump host address")
		}
		if host.Port != 0 {
			target += ":" + strconv.Itoa(int(host.Port))
		}
		chain = append([]string{target}, chain...)
		id = ""
		if host.JumpID != nil {
			id = *host.JumpID
		}
	}
	return strings.Join(chain, ","), nil
}

func forwardingArgs(rule Rule) ([]string, error) {
	bind := strings.Trim(rule.BindAddress, "[]")
	if bind == "" {
		bind = "127.0.0.1"
	}
	if rule.BindPort == 0 || !validForwardHost(bind) {
		return nil, fmt.Errorf("invalid forwarding bind address or port")
	}
	endpoint := net.JoinHostPort(bind, strconv.Itoa(int(rule.BindPort)))
	switch strings.ToLower(string(rule.Kind)) {
	case "dynamic":
		return []string{"-D", endpoint}, nil
	case "local", "remote":
		dest := strings.Trim(rule.DestHost, "[]")
		if !validForwardHost(dest) || rule.DestPort == 0 {
			return nil, fmt.Errorf("invalid forwarding destination")
		}
		flag := "-L"
		if strings.EqualFold(string(rule.Kind), "remote") {
			flag = "-R"
		}
		return []string{flag, endpoint + ":" + net.JoinHostPort(dest, strconv.Itoa(int(rule.DestPort)))}, nil
	default:
		return nil, fmt.Errorf("unknown forwarding type")
	}
}

func validForwardHost(host string) bool {
	return net.ParseIP(host) != nil || (!strings.ContainsAny(host, "@[]") && destinationPattern.MatchString(host))
}

func decodeBody(rw http.ResponseWriter, r *http.Request, dst any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("expected a single JSON value")
	}
	return nil
}

func saveRecord[T any](method, id string, decode func(any) error, records *[]T, idOf func(*T) *string) error {
	var value T
	if method == http.MethodPost {
		if err := decode(&value); err != nil {
			return err
		}
		id = *idOf(&value)
		if id == "" {
			var random [16]byte
			if _, err := rand.Read(random[:]); err != nil {
				return err
			}
			id = hex.EncodeToString(random[:])
			*idOf(&value) = id
		}
	}
	for index := range *records {
		if *idOf(&(*records)[index]) == id {
			if method == http.MethodDelete {
				*records = append((*records)[:index], (*records)[index+1:]...)
			} else {
				(*records)[index] = value
			}
			return nil
		}
	}
	if method == http.MethodDelete {
		return fmt.Errorf("record not found")
	}
	*records = append(*records, value)
	return nil
}

func (w *workspace) registerStoreRoutes(mux *http.ServeMux) {
	if w.store == nil {
		return
	}
	mux.HandleFunc("GET /api/data", func(rw http.ResponseWriter, r *http.Request) {
		respond(rw, w.snapshot())
	})
	mux.HandleFunc("GET /api/serial", func(rw http.ResponseWriter, r *http.Request) {
		respond(rw, serialDevices())
	})
	mux.HandleFunc("POST /api/host-keys/scan", w.handleScanHostKeys)
	mux.HandleFunc("POST /api/keys/generate", w.handleGenerateKey)
	mux.HandleFunc("POST /api/import/ssh-config", func(rw http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, 1<<20))
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		count, err := w.importSSHConfig(string(body))
		if err != nil {
			writeServiceError(rw, r, err, http.StatusBadRequest)
			return
		}
		respond(rw, count)
	})
	mux.HandleFunc("POST /api/import/putty", func(rw http.ResponseWriter, r *http.Request) {
		count, err := w.importPuTTY()
		if err != nil {
			writeServiceError(rw, r, err, http.StatusBadRequest)
			return
		}
		respond(rw, count)
	})
	mux.HandleFunc("POST /api/import/termius", func(rw http.ResponseWriter, r *http.Request) {
		var options struct {
			Path           string `json:"path"`
			IncludeSecrets bool   `json:"include_secrets"`
		}
		if err := decodeBody(rw, r, &options); err != nil {
			http.Error(rw, "Invalid Termius import request", http.StatusBadRequest)
			return
		}
		count, err := w.importTermius(options.Path, options.IncludeSecrets)
		if err != nil {
			writeServiceError(rw, r, err, http.StatusBadRequest)
			return
		}
		respond(rw, count)
	})
	mux.HandleFunc("POST /api/credential/{id}", func(rw http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if err := w.authorizeCredential(id); err != nil {
			writeServiceError(rw, r, err, http.StatusBadRequest)
			return
		}
		secret, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, 4096))
		if err == nil {
			err = w.saveCredential(id, string(secret))
		}
		if err != nil {
			writeServiceError(rw, r, err, http.StatusBadRequest)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/key/{id}", func(rw http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if err := w.findKey(id); err != nil {
			writeServiceError(rw, r, err, http.StatusBadRequest)
			return
		}
		pem, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, 1<<20))
		if err == nil {
			err = w.importPrivateKey(id, pem)
		}
		if err != nil {
			writeServiceError(rw, r, err, http.StatusBadRequest)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	edit := func(rw http.ResponseWriter, r *http.Request) {
		collection, id := r.PathValue("collection"), r.PathValue("id")
		var body []byte
		err := w.requireStore()
		if err == nil && r.Method == http.MethodPost {
			// Read the request before the store is locked, so that a slow
			// client cannot hold the lock.
			body, err = io.ReadAll(http.MaxBytesReader(rw, r.Body, 4<<20))
			if err != nil {
				err = failure(http.StatusBadRequest, err)
			}
		}
		var data Data
		var cleanupFailed bool
		if err == nil {
			data, cleanupFailed, err = w.editCollection(r.Method, collection, id, body)
		}
		if err != nil {
			writeServiceError(rw, r, err, http.StatusBadRequest)
			return
		}
		if cleanupFailed {
			rw.Header().Set("X-KryoTerm-Cleanup", "credential removal unavailable")
		}
		respond(rw, data)
	}
	mux.HandleFunc("POST /api/data/{collection}", edit)
	mux.HandleFunc("DELETE /api/data/{collection}/{id}", edit)
}

func openWorkspaceStore() (*Store, error) {
	if dir := os.Getenv("KRYOTERM_DATA"); dir != "" {
		return OpenStore(dir)
	}
	return OpenStore("")
}
