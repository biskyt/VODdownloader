package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/biskyt/voddownloader/internal/downloader"
	"github.com/biskyt/voddownloader/internal/provider"
	"github.com/biskyt/voddownloader/internal/store"
)

// The stream endpoints pass a provider stream through the server, so that
// the traffic uses the network of the server (for example a VPN). The URLs
// do not contain the provider credentials, so you can open them in VLC.

var streamClient = func() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 30 * time.Second
	tr.DisableCompression = true
	return &http.Client{Transport: tr}
}()

var videoTypes = map[string]string{
	"mp4": "video/mp4", "m4v": "video/mp4", "mkv": "video/x-matroska", "webm": "video/webm",
	"ts": "video/mp2t", "avi": "video/x-msvideo", "mov": "video/quicktime", "mpg": "video/mpeg",
	"mpeg": "video/mpeg", "wmv": "video/x-ms-wmv", "flv": "video/x-flv",
}

func videoType(ext string) string {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	if t, ok := videoTypes[ext]; ok {
		return t
	}
	if t := mime.TypeByExtension("." + ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

func streamKey(pid int64, kind, id string) string {
	return fmt.Sprintf("%d/%s/%s", pid, kind, id)
}

// resolveStream returns the provider, the upstream URL and the extension
// of a movie or an episode.
func (s *Server) resolveStream(r *http.Request) (*store.Provider, string, string, string, error) {
	pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil {
		return nil, "", "", "", errors.New("invalid provider")
	}
	p, err := s.St.Provider(pid)
	if err != nil {
		return nil, "", "", "", err
	}
	if sid := r.PathValue("sid"); sid != "" {
		eid := r.PathValue("eid")
		info, err := s.Cat.SeriesInfo(r.Context(), pid, sid)
		if err != nil {
			return nil, "", "", "", err
		}
		for _, sn := range info.Seasons {
			for _, e := range sn.Episodes {
				if e.ID == eid {
					return p, e.URL, e.Ext, streamKey(pid, "episode", eid), nil
				}
			}
		}
		return nil, "", "", "", store.ErrNotFound
	}
	id := r.PathValue("id")
	d, err := s.Cat.Movie(r.Context(), pid, id)
	if err != nil {
		return nil, "", "", "", err
	}
	return p, d.Info.URL, d.Info.Ext, streamKey(pid, "movie", id), nil
}

func redactErr(err error, p *store.Provider) string {
	msg := err.Error()
	if p.Password != "" {
		msg = strings.ReplaceAll(msg, url.PathEscape(p.Password), "***")
		msg = strings.ReplaceAll(msg, p.Password, "***")
	}
	return msg
}

func writeBusy(w http.ResponseWriter, busy []downloader.BusyDownload) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": "All connections of this provider are in use by downloads.",
		"busy":  busy,
	})
}

// reserveStream checks that a connection is free for a stream and holds it
// for a short time. With preempt, it stops a download to free one.
func (s *Server) reserveStream(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProviderID int64  `json:"provider_id"`
		Kind       string `json:"kind"`
		ID         string `json:"id"`
		Preempt    bool   `json:"preempt"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.St.Provider(in.ProviderID)
	if err != nil {
		serverErr(w, err)
		return
	}
	release, busy, err := s.DL.AcquireStream(streamKey(p.ID, in.Kind, in.ID), p, in.Preempt)
	if errors.Is(err, downloader.ErrBusy) {
		writeBusy(w, busy)
		return
	}
	if err != nil {
		serverErr(w, err)
		return
	}
	release()
	writeJSON(w, map[string]bool{"ok": true})
}

// stream passes a provider stream to the client, with range requests.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	p, upstream, ext, key, err := s.resolveStream(r)
	if err != nil {
		serverErr(w, err)
		return
	}
	release, busy, err := s.DL.AcquireStream(key, p, r.URL.Query().Get("preempt") == "1")
	if errors.Is(err, downloader.ErrBusy) {
		writeBusy(w, busy)
		return
	}
	if err != nil {
		serverErr(w, err)
		return
	}
	defer release()

	var resp *http.Response
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstream, nil)
		if err != nil {
			writeErr(w, http.StatusBadGateway, errors.New(redactErr(err, p)))
			return
		}
		ua := p.UserAgent
		if ua == "" {
			ua = provider.DefaultUserAgent
		}
		req.Header.Set("User-Agent", ua)
		for _, h := range []string{"Range", "If-Range"} {
			if v := r.Header.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
		resp, err = streamClient.Do(req)
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			writeErr(w, http.StatusBadGateway, errors.New(redactErr(err, p)))
			return
		}
		// The provider can still count a connection that just closed, for
		// example after a seek. Try again once after a short wait.
		if attempt == 0 && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests ||
			resp.StatusCode >= 500) {
			resp.Body.Close()
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
				return
			}
			continue
		}
		break
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable:
	default:
		writeErr(w, http.StatusBadGateway, fmt.Errorf("provider returned HTTP %d", resp.StatusCode))
		return
	}
	h := w.Header()
	for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "video/") && !strings.HasPrefix(ct, "audio/") {
		ct = videoType(ext)
	}
	h.Set("Content-Type", ct)
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	buf := make([]byte, 256*1024)
	if _, err := io.CopyBuffer(w, resp.Body, buf); err != nil && r.Context().Err() == nil {
		slog.Debug("stream ended", "err", redactErr(err, p))
	}
}

// localFile plays a file from the library folders.
func (s *Server) localFile(w http.ResponseWriter, r *http.Request) {
	path := filepath.Clean(r.URL.Query().Get("path"))
	allowed := false
	for _, root := range []string{s.St.Setting(store.SettingTVDir), s.St.Setting(store.SettingMovieDir)} {
		root = filepath.Clean(root)
		if root != "/" && strings.HasPrefix(path, root+string(filepath.Separator)) {
			allowed = true
		}
	}
	if !allowed || !filepath.IsAbs(path) {
		writeErr(w, http.StatusForbidden, errors.New("the file is not in a library folder"))
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("file not found"))
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		writeErr(w, http.StatusNotFound, errors.New("file not found"))
		return
	}
	w.Header().Set("Content-Type", videoType(filepath.Ext(path)))
	http.ServeContent(w, r, filepath.Base(path), fi.ModTime(), f)
}
