package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/biskyt/voddownloader/internal/naming"
	"github.com/biskyt/voddownloader/internal/provider"
	"github.com/biskyt/voddownloader/internal/store"
)

// FileMode is the mode of each file and folder that the app makes.
const (
	FileMode os.FileMode = 0o777
	partExt              = ".part"
	// stallTimeout stops a download that receives no data for this time.
	stallTimeout = 90 * time.Second
)

// Manager runs the download queue.
type Manager struct {
	st     *store.Store
	client *http.Client
	wake   chan struct{}

	mu        sync.Mutex
	active    map[int64]*job
	notBefore map[int64]int64 // retry back-off, unix time
	streams   map[string]*streamSlot
}

type job struct {
	cancel context.CancelCauseFunc
	// discard tells the job to delete its partial files when it stops.
	discard    atomic.Bool
	providerID int64
	done       atomic.Int64
	total      atomic.Int64
	// speed is bytes per second, smoothed.
	speed    atomic.Int64
	lastAt   time.Time
	lastDone int64
}

func (j *job) progress() (done, total, speed int64) {
	return j.done.Load(), j.total.Load(), j.speed.Load()
}

// stopReason is the cause given to a cancelled job.
type stopReason struct{ status string }

func (s stopReason) Error() string { return "stopped: " + s.status }

// New returns a manager. Call Run to start it.
func New(st *store.Store) *Manager {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 60 * time.Second
	// Video files do not compress, and gzip breaks byte ranges.
	tr.DisableCompression = true
	return &Manager{
		st:        st,
		client:    &http.Client{Transport: tr},
		wake:      make(chan struct{}, 1),
		active:    map[int64]*job{},
		streams:   map[string]*streamSlot{},
		notBefore: map[int64]int64{},
	}
}

// Wake makes the manager check the queue now.
func (m *Manager) Wake() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// ActiveCount returns the number of running downloads.
func (m *Manager) ActiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active)
}

// TotalSpeed returns the sum of the speeds of running downloads.
func (m *Manager) TotalSpeed() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var s int64
	for _, j := range m.active {
		s += j.speed.Load()
	}
	return s
}

func (m *Manager) stop(id int64, status string) {
	m.mu.Lock()
	j, ok := m.active[id]
	m.mu.Unlock()
	if ok {
		j.cancel(stopReason{status})
	}
}

// StopAll stops all running downloads and puts them back in the queue.
func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.active {
		j.cancel(stopReason{StatusQueued})
	}
}

// Run runs the queue until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	persist := time.NewTicker(5 * time.Second)
	defer persist.Stop()
	for {
		m.schedule(ctx)
		select {
		case <-ctx.Done():
			m.StopAll()
			return
		case <-m.wake:
		case <-tick.C:
			m.updateSpeeds()
		case <-persist.C:
			m.persistProgress()
		}
	}
}

func (m *Manager) updateSpeeds() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for _, j := range m.active {
		done := j.done.Load()
		if !j.lastAt.IsZero() {
			dt := now.Sub(j.lastAt).Seconds()
			if dt > 0 {
				inst := int64(float64(done-j.lastDone) / dt)
				old := j.speed.Load()
				if old == 0 {
					j.speed.Store(inst)
				} else {
					j.speed.Store((old*2 + inst) / 3)
				}
			}
		}
		j.lastAt, j.lastDone = now, done
	}
}

func (m *Manager) persistProgress() {
	m.mu.Lock()
	type p struct{ id, done, total int64 }
	var ps []p
	for id, j := range m.active {
		ps = append(ps, p{id, j.done.Load(), j.total.Load()})
	}
	m.mu.Unlock()
	for _, x := range ps {
		_, _ = m.st.DB.Exec(`UPDATE downloads SET bytes_done=?, bytes_total=? WHERE id=?`, x.done, x.total, x.id)
	}
}

// schedule starts queued downloads while each provider has free connections.
func (m *Manager) schedule(ctx context.Context) {
	if m.Paused() {
		return
	}
	providers, err := m.st.Providers()
	if err != nil {
		slog.Error("load providers", "err", err)
		return
	}
	limits := map[int64]int{}
	pmap := map[int64]*store.Provider{}
	for _, p := range providers {
		limits[p.ID] = p.MaxConnections
		pmap[p.ID] = p
	}
	queued, err := queryDownloads(m.st.DB, `WHERE d.status='queued'`+queueOrder+` LIMIT 500`)
	if err != nil {
		slog.Error("load queue", "err", err)
		return
	}
	now := time.Now().Unix()
	m.mu.Lock()
	defer m.mu.Unlock()
	used := map[int64]int{}
	for _, j := range m.active {
		used[j.providerID]++
	}
	for _, s := range m.streams {
		used[s.providerID]++
	}
	for _, d := range queued {
		if _, running := m.active[d.ID]; running {
			continue
		}
		p := pmap[d.ProviderID]
		if p == nil {
			continue
		}
		if used[d.ProviderID] >= limits[d.ProviderID] {
			continue
		}
		if nb := m.notBefore[d.ID]; nb > now {
			// A file that waits for a retry keeps its place, so later files
			// of the same provider do not start before it.
			used[d.ProviderID]++
			continue
		}
		used[d.ProviderID]++
		jctx, cancel := context.WithCancelCause(ctx)
		j := &job{cancel: cancel, providerID: d.ProviderID}
		j.done.Store(d.BytesDone)
		j.total.Store(d.BytesTotal)
		m.active[d.ID] = j
		if _, err := m.st.DB.Exec(`UPDATE downloads SET status='downloading', error='' WHERE id=?`, d.ID); err != nil {
			slog.Error("mark downloading", "err", err)
		}
		go m.runJob(jctx, j, d, p)
	}
}

func (m *Manager) runJob(ctx context.Context, j *job, d *Download, p *store.Provider) {
	err := m.download(ctx, j, d, p)
	if err != nil && j.discard.Load() {
		m.cleanup(d)
	}
	m.mu.Lock()
	delete(m.active, d.ID)
	m.mu.Unlock()
	done, total, _ := j.progress()

	var reason stopReason
	switch {
	case err == nil:
		m.mu.Lock()
		delete(m.notBefore, d.ID)
		m.mu.Unlock()
		_, _ = m.st.DB.Exec(`UPDATE downloads SET status='done', bytes_done=?, bytes_total=?, error='',
			finished_at=unixepoch() WHERE id=?`, done, total, d.ID)
		slog.Info("download complete", "file", d.DestPath)
	case errors.Is(err, errExists):
		_, _ = m.st.DB.Exec(`UPDATE downloads SET status='skipped', error='file already exists',
			finished_at=unixepoch() WHERE id=?`, d.ID)
	case ctx.Err() != nil:
		// A stop from the queue (pause, cancel, remove, queue pause) or an
		// app shutdown. This is not a failure and does not use a retry.
		if !errors.As(context.Cause(ctx), &reason) {
			reason.status = StatusQueued
		}
		// Pause, cancel and remove set the status themselves. A stop for
		// a queue pause or a shutdown puts the row back in the queue.
		_, _ = m.st.DB.Exec(`UPDATE downloads SET bytes_done=?, bytes_total=?,
			status=CASE WHEN status='downloading' THEN ? ELSE status END WHERE id=?`,
			done, total, reason.status, d.ID)
	default:
		attempts := d.Attempts + 1
		maxRetries := m.st.SettingInt(store.SettingRetries)
		msg := err.Error()
		slog.Warn("download failed", "file", d.DestPath, "attempt", attempts, "err", msg)
		if attempts > maxRetries {
			_, _ = m.st.DB.Exec(`UPDATE downloads SET status='failed', error=?, attempts=?, bytes_done=?,
				bytes_total=? WHERE id=?`, msg, attempts, done, total, d.ID)
		} else {
			delay := retryDelay(m.st.SettingInt(store.SettingRetryMinutes), attempts)
			m.mu.Lock()
			m.notBefore[d.ID] = time.Now().Unix() + delay
			m.mu.Unlock()
			_, _ = m.st.DB.Exec(`UPDATE downloads SET status='queued', error=?, attempts=?, bytes_done=?,
				bytes_total=? WHERE id=?`, fmt.Sprintf("%s (retry %d of %d in %ds)", msg, attempts, maxRetries, delay),
				attempts, done, total, d.ID)
		}
	}
	m.Wake()
}

var errExists = errors.New("file exists")

// retryDelay returns the wait in seconds before a retry: the base time,
// doubled for each failed attempt, with a maximum of one hour.
func retryDelay(baseMinutes, attempts int) int64 {
	if baseMinutes < 1 {
		baseMinutes = 1
	}
	d := int64(baseMinutes) * 60
	for i := 1; i < attempts && d < 3600; i++ {
		d *= 2
	}
	if d > 3600 {
		d = 3600
	}
	return d
}

// streamURL returns the URL to download. For an Xtream provider it uses
// the current credentials, so a password change does not break the queue.
func streamURL(d *Download, p *store.Provider) string {
	if p.Type != "xtream" || d.RemoteID == "" {
		return d.URL
	}
	x, err := provider.NewXtream(p.URL, p.Username, p.Password, p.UserAgent)
	if err != nil {
		return d.URL
	}
	ext := strings.TrimPrefix(filepath.Ext(d.DestPath), ".")
	if d.Kind == "movie" {
		return x.MovieURL(d.RemoteID, ext)
	}
	return x.EpisodeURL(d.RemoteID, ext)
}

func redact(err error, p *store.Provider) error {
	if err == nil || p.Password == "" {
		return err
	}
	s := strings.ReplaceAll(err.Error(), url.PathEscape(p.Password), "***")
	s = strings.ReplaceAll(s, p.Password, "***")
	return errors.New(s)
}

func (m *Manager) download(ctx context.Context, j *job, d *Download, p *store.Provider) error {
	if _, err := os.Stat(d.DestPath); err == nil {
		return errExists
	}
	if err := MkdirAll(filepath.Dir(d.DestPath)); err != nil {
		return fmt.Errorf("create folder: %w", err)
	}
	part := d.DestPath + partExt
	var offset int64
	if fi, err := os.Stat(part); err == nil {
		offset = fi.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL(d, p), nil)
	if err != nil {
		return redact(err, p)
	}
	ua := p.UserAgent
	if ua == "" {
		ua = provider.DefaultUserAgent
	}
	req.Header.Set("User-Agent", ua)
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return redact(err, p)
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY
	switch {
	case resp.StatusCode == http.StatusPartialContent && offset > 0:
		flags |= os.O_APPEND
		if resp.ContentLength > 0 {
			j.total.Store(offset + resp.ContentLength)
		}
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0:
		// The part file is already complete.
		resp.Body.Close()
		return m.finish(ctx, d, p, part)
	case resp.StatusCode == http.StatusOK:
		flags |= os.O_TRUNC
		offset = 0
		j.total.Store(resp.ContentLength)
	default:
		return fmt.Errorf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	if ct := resp.Header.Get("Content-Type"); strings.HasPrefix(ct, "text/html") || strings.Contains(ct, "mpegurl") {
		return fmt.Errorf("provider sent %s, not a video file", ct)
	}
	j.done.Store(offset)

	f, err := os.OpenFile(part, flags, FileMode)
	if err != nil {
		return err
	}
	_ = os.Chmod(part, FileMode)

	// Stop the request when no data arrives for stallTimeout.
	stall := time.AfterFunc(stallTimeout, func() { resp.Body.Close() })
	buf := make([]byte, 256*1024)
	var werr error
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(stallTimeout)
			if _, werr = f.Write(buf[:n]); werr != nil {
				break
			}
			j.done.Add(int64(n))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if ctx.Err() != nil {
				werr = ctx.Err()
			} else {
				werr = fmt.Errorf("read: %w", rerr)
			}
			break
		}
	}
	stall.Stop()
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return redact(werr, p)
	}
	if total := j.total.Load(); total > 0 && j.done.Load() < total {
		return fmt.Errorf("connection closed at %d of %d bytes", j.done.Load(), total)
	}
	return m.finish(ctx, d, p, part)
}

// finish gets the subtitles, then renames the part file. The subtitles come
// first, so that a media server finds them when it first sees the video.
func (m *Manager) finish(ctx context.Context, d *Download, p *store.Provider, part string) error {
	m.downloadSubtitles(ctx, d, p)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(part, d.DestPath); err != nil {
		return err
	}
	_ = os.Chmod(d.DestPath, FileMode)
	return nil
}

// downloadSubtitles gets the forced subtitle files that the provider
// lists. A failure is logged and does not fail the video download.
func (m *Manager) downloadSubtitles(ctx context.Context, d *Download, p *store.Provider) {
	for _, s := range d.Subtitles {
		if !s.Forced {
			continue
		}
		dest := naming.SubtitlePath(d.DestPath, s.Lang, true, s.Ext)
		if err := m.fetchSmall(ctx, s.URL, dest, p); err != nil {
			slog.Warn("subtitle download failed", "file", dest, "err", redact(err, p))
		}
	}
}

func (m *Manager) fetchSmall(ctx context.Context, rawURL, dest string, p *store.Provider) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	ua := p.UserAgent
	if ua == "" {
		ua = provider.DefaultUserAgent
	}
	req.Header.Set("User-Agent", ua)
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, FileMode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, 20<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	_ = os.Chmod(dest, FileMode)
	return err
}

// MkdirAll makes a folder and its parents with mode 0777. It sets the mode
// explicitly, because the process umask removes bits at create time.
func MkdirAll(dir string) error {
	dir = filepath.Clean(dir)
	if fi, err := os.Stat(dir); err == nil {
		if !fi.IsDir() {
			return fmt.Errorf("%s is not a folder", dir)
		}
		return nil
	}
	if parent := filepath.Dir(dir); parent != dir {
		if err := MkdirAll(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, FileMode); err != nil && !os.IsExist(err) {
		return err
	}
	return os.Chmod(dir, FileMode)
}

// discard stops a download and deletes its partial files. When the download
// runs, the job deletes the files after it stops, so that it does not
// create them again.
func (m *Manager) discard(d *Download) {
	if d == nil || d.Status == StatusDone || d.Status == StatusSkipped {
		return
	}
	m.mu.Lock()
	j, running := m.active[d.ID]
	if running {
		j.discard.Store(true)
		j.cancel(stopReason{StatusCancelled})
	}
	m.mu.Unlock()
	if !running {
		m.cleanup(d)
	}
}

// cleanup deletes the part file of a download that did not complete, and
// subtitle files when there is no video. Then it deletes the folders of the
// download that are empty, up to the library folder. It never deletes a
// folder that contains a file.
func (m *Manager) cleanup(d *Download) {
	_ = os.Remove(d.DestPath + partExt)
	if _, err := os.Stat(d.DestPath); err == nil {
		return
	}
	for _, s := range d.Subtitles {
		if s.Forced {
			_ = os.Remove(naming.SubtitlePath(d.DestPath, s.Lang, true, s.Ext))
		}
	}
	removeEmptyDirs(filepath.Dir(d.DestPath),
		[]string{m.st.Setting(store.SettingTVDir), m.st.Setting(store.SettingMovieDir)})
}

// removeEmptyDirs deletes dir and its parents while they are empty. It stops
// at a library root, and does nothing for a folder outside the roots.
func removeEmptyDirs(dir string, roots []string) {
	dir = filepath.Clean(dir)
	var root string
	for _, r := range roots {
		r = filepath.Clean(r)
		if r != "" && r != "/" && strings.HasPrefix(dir, r+string(filepath.Separator)) {
			root = r
			break
		}
	}
	if root == "" {
		return
	}
	for dir != root && strings.HasPrefix(dir, root+string(filepath.Separator)) {
		// os.Remove deletes only an empty folder.
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}
