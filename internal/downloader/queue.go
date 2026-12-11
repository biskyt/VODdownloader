// Package downloader manages the download queue.
package downloader

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/biskyt/voddownloader/internal/provider"
	"github.com/biskyt/voddownloader/internal/store"
)

// Download statuses.
const (
	StatusQueued      = "queued"
	StatusDownloading = "downloading"
	StatusPaused      = "paused"
	StatusDone        = "done"
	StatusFailed      = "failed"
	StatusCancelled   = "cancelled"
	StatusSkipped     = "skipped"
)

// Download is one row of the queue.
type Download struct {
	ID         int64               `json:"id"`
	ProviderID int64               `json:"provider_id"`
	Provider   string              `json:"provider"`
	Kind       string              `json:"kind"`
	RemoteID   string              `json:"remote_id"`
	ParentID   string              `json:"parent_id"`
	Title      string              `json:"title"`
	SeriesName string              `json:"series_name"`
	Season     int                 `json:"season"`
	Episode    int                 `json:"episode"`
	Year       int                 `json:"year"`
	Poster     string              `json:"poster"`
	URL        string              `json:"-"`
	DestPath   string              `json:"dest_path"`
	Subtitles  []provider.Subtitle `json:"-"`
	Status     string              `json:"status"`
	Priority   int                 `json:"priority"`
	Batch      int64               `json:"batch"`
	BytesDone  int64               `json:"bytes_done"`
	BytesTotal int64               `json:"bytes_total"`
	Error      string              `json:"error"`
	Attempts   int                 `json:"attempts"`
	CreatedAt  int64               `json:"created_at"`
	FinishedAt int64               `json:"finished_at"`
	Speed      int64               `json:"speed"`
}

const dlCols = `d.id,d.provider_id,coalesce(p.name,''),d.kind,d.remote_id,d.parent_id,d.title,d.series_name,
	d.season,d.episode,d.year,d.poster,d.url,d.dest_path,d.subtitles,d.status,d.priority,d.batch,
	d.bytes_done,d.bytes_total,d.error,d.attempts,d.created_at,d.finished_at`

const dlFrom = ` FROM downloads d LEFT JOIN providers p ON p.id=d.provider_id`

// queueOrder downloads by priority, then in the order that the batches
// were added. In a batch, episodes go in season and episode order.
const queueOrder = ` ORDER BY d.priority DESC, d.batch, d.season, d.episode, d.id`

func scanDownload(sc interface{ Scan(...any) error }) (*Download, error) {
	d := &Download{}
	var subs string
	if err := sc.Scan(&d.ID, &d.ProviderID, &d.Provider, &d.Kind, &d.RemoteID, &d.ParentID, &d.Title,
		&d.SeriesName, &d.Season, &d.Episode, &d.Year, &d.Poster, &d.URL, &d.DestPath, &subs, &d.Status,
		&d.Priority, &d.Batch, &d.BytesDone, &d.BytesTotal, &d.Error, &d.Attempts, &d.CreatedAt,
		&d.FinishedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(subs), &d.Subtitles)
	return d, nil
}

func queryDownloads(db *sql.DB, where string, args ...any) ([]*Download, error) {
	rows, err := db.Query(`SELECT `+dlCols+dlFrom+` `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Download{}
	for rows.Next() {
		d, err := scanDownload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Request is one file to add to the queue.
type Request struct {
	ProviderID int64
	Kind       string // movie or episode
	RemoteID   string
	ParentID   string
	Title      string
	SeriesName string
	Season     int
	Episode    int
	Year       int
	Poster     string
	URL        string
	DestPath   string
	Subtitles  []provider.Subtitle
}

// AddResult tells the caller what Add did.
type AddResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
}

// ErrNoRequests is returned when Add gets an empty list.
var ErrNoRequests = errors.New("nothing to download")

// Add puts requests in the queue as one batch. A file that is already in
// the queue is skipped. A failed or cancelled row for the same file is
// replaced.
func (m *Manager) Add(reqs []Request) (AddResult, error) {
	var res AddResult
	if len(reqs) == 0 {
		return res, ErrNoRequests
	}
	tx, err := m.st.DB.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	var batch int64
	if err := tx.QueryRow(`SELECT coalesce(max(batch),0)+1 FROM downloads`).Scan(&batch); err != nil {
		return res, err
	}
	for _, r := range reqs {
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM downloads WHERE dest_path=? AND status IN ('queued','downloading','paused')`,
			r.DestPath).Scan(&n); err != nil {
			return res, err
		}
		if n > 0 {
			res.Skipped++
			continue
		}
		if _, err := tx.Exec(`DELETE FROM downloads WHERE dest_path=? AND status IN ('failed','cancelled')`, r.DestPath); err != nil {
			return res, err
		}
		subs, _ := json.Marshal(r.Subtitles)
		if r.Subtitles == nil {
			subs = []byte("[]")
		}
		if _, err := tx.Exec(`INSERT INTO downloads(provider_id,kind,remote_id,parent_id,title,series_name,season,
			episode,year,poster,url,dest_path,subtitles,batch) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.ProviderID, r.Kind, r.RemoteID, r.ParentID, r.Title, r.SeriesName, r.Season, r.Episode,
			r.Year, r.Poster, r.URL, r.DestPath, string(subs), batch); err != nil {
			return res, err
		}
		res.Added++
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	m.Wake()
	return res, nil
}

// List returns the queue. The filter is "active" (queued, downloading,
// paused and failed) or "history" (done, skipped and cancelled).
func (m *Manager) List(filter string) ([]*Download, error) {
	var where string
	switch filter {
	case "history":
		where = `WHERE d.status IN ('done','skipped','cancelled') ORDER BY d.finished_at DESC, d.id DESC LIMIT 500`
	default:
		where = `WHERE d.status IN ('queued','downloading','paused','failed')` +
			` ORDER BY CASE d.status WHEN 'downloading' THEN 0 WHEN 'queued' THEN 1 WHEN 'paused' THEN 2 ELSE 3 END,` +
			strings.TrimPrefix(queueOrder, " ORDER BY")
	}
	list, err := queryDownloads(m.st.DB, where)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	for _, d := range list {
		if j, ok := m.active[d.ID]; ok {
			d.BytesDone, d.BytesTotal, d.Speed = j.progress()
		}
	}
	m.mu.Unlock()
	return list, nil
}

// QueuedKeys returns the status of each file of a provider that is in the
// active queue, by remote ID.
func (m *Manager) QueuedKeys(pid int64, kind string) (map[string]string, error) {
	rows, err := m.st.DB.Query(`SELECT remote_id, status FROM downloads WHERE provider_id=? AND kind=?
		AND status IN ('queued','downloading','paused','failed')`, pid, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, st string
		if err := rows.Scan(&id, &st); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}

// Action changes one download. The action is pause, resume, retry,
// cancel, remove or top.
func (m *Manager) Action(id int64, action string) error {
	var err error
	switch action {
	case "pause":
		m.stop(id, StatusPaused)
		_, err = m.st.DB.Exec(`UPDATE downloads SET status='paused' WHERE id=? AND status IN ('queued','downloading')`, id)
	case "resume", "retry":
		m.mu.Lock()
		delete(m.notBefore, id)
		m.mu.Unlock()
		_, err = m.st.DB.Exec(`UPDATE downloads SET status='queued', error='', attempts=0
			WHERE id=? AND status IN ('paused','failed','cancelled')`, id)
	case "cancel":
		m.stop(id, StatusCancelled)
		var path string
		_ = m.st.DB.QueryRow(`SELECT dest_path FROM downloads WHERE id=?`, id).Scan(&path)
		_, err = m.st.DB.Exec(`UPDATE downloads SET status='cancelled', finished_at=unixepoch()
			WHERE id=? AND status IN ('queued','downloading','paused','failed')`, id)
		if path != "" {
			removePart(path)
		}
	case "remove":
		m.stop(id, StatusCancelled)
		var path, status string
		_ = m.st.DB.QueryRow(`SELECT dest_path, status FROM downloads WHERE id=?`, id).Scan(&path, &status)
		_, err = m.st.DB.Exec(`DELETE FROM downloads WHERE id=?`, id)
		if path != "" && status != StatusDone {
			removePart(path)
		}
	case "top":
		_, err = m.st.DB.Exec(`UPDATE downloads SET priority=(SELECT coalesce(max(priority),0)+1 FROM downloads)
			WHERE id=?`, id)
	default:
		return fmt.Errorf("unknown action %q", action)
	}
	m.Wake()
	return err
}

// BulkAction applies an action to many downloads. "clear_history" removes
// finished rows, "retry_failed" queues all failed rows again.
func (m *Manager) BulkAction(action string) error {
	var err error
	switch action {
	case "clear_history":
		_, err = m.st.DB.Exec(`DELETE FROM downloads WHERE status IN ('done','skipped','cancelled')`)
	case "retry_failed":
		m.mu.Lock()
		m.notBefore = map[int64]int64{}
		m.mu.Unlock()
		_, err = m.st.DB.Exec(`UPDATE downloads SET status='queued', error='', attempts=0 WHERE status='failed'`)
	case "pause_all":
		err = m.st.SetSetting(store.SettingQueuePaused, "true")
		m.StopAll()
	case "resume_all":
		err = m.st.SetSetting(store.SettingQueuePaused, "false")
	default:
		return fmt.Errorf("unknown action %q", action)
	}
	m.Wake()
	return err
}

// Paused reports if the whole queue is paused.
func (m *Manager) Paused() bool {
	return m.st.Setting(store.SettingQueuePaused) == "true"
}
