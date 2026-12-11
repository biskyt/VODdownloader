package downloader

import (
	"errors"
	"fmt"
	"time"

	"github.com/biskyt/voddownloader/internal/store"
)

// A stream uses one provider connection, in the same way as a download.
// A video player sends many range requests for one video (for example
// when you seek), so one slot serves all requests with the same key. The
// slot stays for streamGrace after the last request ends, so that a seek
// or a short pause does not let a download take the connection.
var streamGrace = 60 * time.Second

type streamSlot struct {
	providerID int64
	refs       int
	timer      *time.Timer
}

// ErrBusy is returned when all connections of a provider are in use.
var ErrBusy = errors.New("all provider connections are in use")

// BusyDownload is a download that uses a provider connection.
type BusyDownload struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// StreamCount returns the number of active stream slots.
func (m *Manager) StreamCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.streams)
}

// AcquireStream reserves a provider connection for a stream. With preempt,
// it stops a running download of the provider when no connection is free.
// The download goes back to the queue and continues later from the same
// byte. Call the returned function when the request ends.
func (m *Manager) AcquireStream(key string, p *store.Provider, preempt bool) (func(), []BusyDownload, error) {
	m.mu.Lock()
	if s, ok := m.streams[key]; ok {
		s.refs++
		if s.timer != nil {
			s.timer.Stop()
			s.timer = nil
		}
		m.mu.Unlock()
		return m.releaser(key), nil, nil
	}
	used := 0
	var running []int64
	for id, j := range m.active {
		if j.providerID == p.ID {
			used++
			running = append(running, id)
		}
	}
	for _, s := range m.streams {
		if s.providerID == p.ID {
			used++
		}
	}
	var stopped *job
	if used >= p.MaxConnections {
		if !preempt || len(running) == 0 {
			busy := m.busyLocked(running)
			m.mu.Unlock()
			return nil, busy, ErrBusy
		}
		// Stop the download that started last.
		last := running[0]
		for _, id := range running {
			if id > last {
				last = id
			}
		}
		stopped = m.active[last]
		stopped.cancel(stopReason{StatusQueued})
	}
	m.streams[key] = &streamSlot{providerID: p.ID, refs: 1}
	m.mu.Unlock()

	if stopped != nil {
		// Wait until the download has closed its connection, so that the
		// provider does not see one connection too many.
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			m.mu.Lock()
			still := false
			for _, j := range m.active {
				if j == stopped {
					still = true
				}
			}
			m.mu.Unlock()
			if !still {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	return m.releaser(key), nil, nil
}

func (m *Manager) busyLocked(ids []int64) []BusyDownload {
	out := []BusyDownload{}
	for _, id := range ids {
		var title, series string
		var se, ep int
		_ = m.st.DB.QueryRow(`SELECT title, series_name, season, episode FROM downloads WHERE id=?`, id).
			Scan(&title, &series, &se, &ep)
		if series != "" {
			title = series + " " + episodeCode(se, ep)
		}
		out = append(out, BusyDownload{ID: id, Title: title})
	}
	return out
}

func episodeCode(s, e int) string {
	return fmt.Sprintf("S%02dE%02d", s, e)
}

func (m *Manager) releaser(key string) func() {
	done := false
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if done {
			return
		}
		done = true
		s, ok := m.streams[key]
		if !ok {
			return
		}
		s.refs--
		if s.refs > 0 {
			return
		}
		s.timer = time.AfterFunc(streamGrace, func() {
			m.mu.Lock()
			if cur, ok := m.streams[key]; ok && cur == s && s.refs == 0 {
				delete(m.streams, key)
			}
			m.mu.Unlock()
			m.Wake()
		})
	}
}
