package main

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"time"
)

type sftpWire struct {
	io.Reader
	io.Writer
}

func (w *workspace) registerFilesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/files/{action}", w.handleFiles)
	mux.HandleFunc("POST /api/files/{action}", w.handleFiles)
}

func (w *workspace) handleFiles(response http.ResponseWriter, request *http.Request) {
	action := request.PathValue("action")
	query := request.URL.Query()
	target := fileTarget{Host: query.Get("host"), Destination: query.Get("destination")}
	if value := query.Get("port"); value != "" {
		port, err := strconv.ParseUint(value, 10, 16)
		if err != nil {
			http.Error(response, "Invalid SSH port", http.StatusBadRequest)
			return
		}
		target.Port = uint16(port)
	}
	options, err := w.prepareFileTarget(target)
	if err != nil {
		writeServiceError(response, request, err, http.StatusBadRequest)
		return
	}
	read := action == "list" || action == "download"
	write := action == "upload" || action == "mkdir" || action == "remove" || action == "rename"
	if !read && !write {
		http.NotFound(response, request)
		return
	}
	if read && request.Method != http.MethodGet || write && request.Method != http.MethodPost {
		http.Error(response, "Invalid file operation method", http.StatusMethodNotAllowed)
		return
	}
	remote := query.Get("path")
	if remote == "" && action == "list" {
		remote = "."
	}
	if !validRemotePath(remote) {
		http.Error(response, "Invalid remote path", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), 15*time.Minute)
	defer cancel()
	answered := false
	var downloadErr error
	err = w.withSFTP(ctx, options, func(client *sftpClient) error {
		switch action {
		case "list":
			current, err := client.RealPath(remote)
			if err != nil {
				return err
			}
			entries, err := client.List(current)
			if err != nil {
				return err
			}
			respond(response, struct {
				Path    string      `json:"path"`
				Entries []sftpEntry `json:"entries"`
			}{current, entries})
			answered = true
			return nil
		case "download":
			entry, err := client.Stat(remote)
			if err != nil {
				return err
			}
			if entry.IsDir {
				return errSelectFile
			}
			response.Header().Set("Content-Type", "application/octet-stream")
			response.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(remote)}))
			response.Header().Set("Content-Length", strconv.FormatUint(entry.Size, 10))
			answered = true
			downloadErr = client.Download(remote, response)
			return nil
		case "upload":
			return client.Upload(remote, request.Body)
		case "mkdir":
			return client.Mkdir(remote)
		case "remove":
			return client.Remove(remote, query.Get("directory") == "true")
		default: // rename
			next := query.Get("to")
			if !validRemotePath(next) {
				return errInvalidDestination
			}
			return client.Rename(remote, next)
		}
	})
	if downloadErr != nil {
		// Headers and part of the body are already sent; abort the connection so
		// the browser marks the download failed instead of keeping a short file.
		panic(http.ErrAbortHandler)
	}
	if answered {
		return
	}
	if err != nil {
		writeServiceError(response, request, err, http.StatusBadGateway)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}
