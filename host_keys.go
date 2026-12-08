package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// recoverHostKey uses the SSH client when ssh-keyscan cannot fetch a key.
// The probe has no credentials, user configuration, or remote session.
// Its temporary host file only supplies a candidate for user approval.
func recoverHostKey(ctx context.Context, host string, port uint16) []scannedHostKey {
	path, cleanup, err := knownHostsFile(nil)
	if err != nil {
		return nil
	}
	defer cleanup()
	pathOption := strings.NewReplacer("\\", "/", "%", "%%", "$", "\\$").Replace(path)
	args := []string{"-F", "none", "-N", "-T", "-p", strconv.Itoa(int(port)),
		"-o", "ConnectTimeout=3", "-o", "BatchMode=yes",
		"-o", "PreferredAuthentications=none", "-o", "PubkeyAuthentication=no",
		"-o", "PasswordAuthentication=no", "-o", "KbdInteractiveAuthentication=no",
		"-o", "IdentityFile=none", "-o", "IdentityAgent=none", "-o", "IdentitiesOnly=yes",
		"-o", "StrictHostKeyChecking=accept-new", "-o", "UpdateHostKeys=no",
		"-o", "GlobalKnownHostsFile=none", "-o", "UserKnownHostsFile=\"" + pathOption + "\"",
		"--", host}
	// The key is written during host verification, before authentication fails.
	_ = hideConsoleWindow(exec.CommandContext(ctx, "ssh", args...)).Run()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return parseHostKeys(host, port, string(data))
}

type scannedHostKey struct {
	KnownHost
	Fingerprint string `json:"fingerprint"`
}

func parseHostKeys(host string, port uint16, scan string) []scannedHostKey {
	keys := []scannedHostKey{}
	seen := make(map[string]bool)
	for _, line := range strings.Split(scan, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		algorithm, encoded := fields[1], fields[2]
		if !strings.HasPrefix(algorithm, "ssh-") && !strings.HasPrefix(algorithm, "ecdsa-") {
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(decoded) == 0 {
			continue
		}
		key := algorithm + " " + encoded
		if seen[key] {
			continue
		}
		seen[key] = true
		digest := sha256.Sum256(decoded)
		keys = append(keys, scannedHostKey{KnownHost{Host: host, Port: port, Key: key}, "SHA256:" + base64.RawStdEncoding.EncodeToString(digest[:])})
	}
	return keys
}

func (w *workspace) handleScanHostKeys(response http.ResponseWriter, request *http.Request) {
	var target struct {
		Address string `json:"address"`
		Port    uint16 `json:"port"`
	}
	if err := decodeBody(response, request, &target); err != nil {
		http.Error(response, "Invalid SSH host", http.StatusBadRequest)
		return
	}
	keys, err := w.scanHostKeys(request.Context(), target.Address, target.Port)
	if err != nil {
		writeServiceError(response, request, err, http.StatusBadGateway)
		return
	}
	respond(response, keys)
}
