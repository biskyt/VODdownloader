package store

import (
	"database/sql"
	"errors"
	"strconv"
)

// Setting keys and default values.
const (
	SettingActiveProvider  = "active_provider"
	SettingTVDir           = "tv_dir"
	SettingMovieDir        = "movie_dir"
	SettingRefreshHours    = "refresh_hours"
	SettingStripPrefix     = "strip_prefix_regex"
	SettingQueuePaused     = "queue_paused"
	SettingRetries         = "max_retries"
	SettingRetryMinutes    = "retry_base_minutes"
	DefaultStripPrefixExpr = `^\s*(\[[^\]]{1,12}\]|\|[^|]{1,12}\||[A-Z]{2,3}(-[A-Z0-9]{1,4})?\s*[|▎]|[A-Z0-9]{2,4}(-[A-Z0-9]{1,4})?\s+-\s+)\s*`
)

var defaults = map[string]string{
	SettingTVDir:        "/mediaroot/tvshows",
	SettingMovieDir:     "/mediaroot/movies",
	SettingRefreshHours: "24",
	SettingStripPrefix:  DefaultStripPrefixExpr,
	SettingQueuePaused:  "false",
	SettingRetries:      "5",
	SettingRetryMinutes: "2",
}

// Settings returns all settings, with defaults for keys that are not set.
func (s *Store) Settings() (map[string]string, error) {
	out := map[string]string{}
	for k, v := range defaults {
		out[k] = v
	}
	rows, err := s.DB.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// Setting returns one setting value or its default.
func (s *Store) Setting(key string) string {
	var v string
	err := s.DB.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if err != nil {
		return defaults[key]
	}
	return v
}

// SettingInt returns a setting as an integer.
func (s *Store) SettingInt(key string) int {
	n, _ := strconv.Atoi(s.Setting(key))
	return n
}

// SetSetting writes a setting.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.DB.Exec(`INSERT INTO settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// Provider is an IPTV source.
type Provider struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	URL            string `json:"url"`
	Username       string `json:"username"`
	Password       string `json:"password,omitempty"`
	MaxConnections int    `json:"max_connections"`
	UserAgent      string `json:"user_agent"`
	LastRefresh    int64  `json:"last_refresh"`
	RefreshError   string `json:"refresh_error"`
}

const providerCols = `id,name,type,url,username,password,max_connections,user_agent,last_refresh,refresh_error`

func scanProvider(sc interface{ Scan(...any) error }) (*Provider, error) {
	p := &Provider{}
	err := sc.Scan(&p.ID, &p.Name, &p.Type, &p.URL, &p.Username, &p.Password,
		&p.MaxConnections, &p.UserAgent, &p.LastRefresh, &p.RefreshError)
	if err != nil {
		return nil, err
	}
	if p.MaxConnections < 1 {
		p.MaxConnections = 1
	}
	return p, nil
}

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Providers returns all providers.
func (s *Store) Providers() ([]*Provider, error) {
	rows, err := s.DB.Query(`SELECT ` + providerCols + ` FROM providers ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Provider{}
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Provider returns one provider.
func (s *Store) Provider(id int64) (*Provider, error) {
	p, err := scanProvider(s.DB.QueryRow(`SELECT `+providerCols+` FROM providers WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// SaveProvider creates the provider when ID is 0, otherwise it updates it.
// An empty password on update keeps the stored password.
func (s *Store) SaveProvider(p *Provider) error {
	if p.MaxConnections < 1 {
		p.MaxConnections = 1
	}
	if p.ID == 0 {
		res, err := s.DB.Exec(`INSERT INTO providers(name,type,url,username,password,max_connections,user_agent)
			VALUES(?,?,?,?,?,?,?)`, p.Name, p.Type, p.URL, p.Username, p.Password, p.MaxConnections, p.UserAgent)
		if err != nil {
			return err
		}
		p.ID, err = res.LastInsertId()
		return err
	}
	if p.Password == "" {
		_, err := s.DB.Exec(`UPDATE providers SET name=?,type=?,url=?,username=?,max_connections=?,user_agent=? WHERE id=?`,
			p.Name, p.Type, p.URL, p.Username, p.MaxConnections, p.UserAgent, p.ID)
		return err
	}
	_, err := s.DB.Exec(`UPDATE providers SET name=?,type=?,url=?,username=?,password=?,max_connections=?,user_agent=? WHERE id=?`,
		p.Name, p.Type, p.URL, p.Username, p.Password, p.MaxConnections, p.UserAgent, p.ID)
	return err
}

// DeleteProvider removes a provider, its catalogue and its queued downloads.
func (s *Store) DeleteProvider(id int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM items WHERE provider_id=?`,
		`DELETE FROM categories WHERE provider_id=?`,
		`DELETE FROM m3u_episodes WHERE provider_id=?`,
		`DELETE FROM downloads WHERE provider_id=? AND status IN ('queued','failed','paused')`,
		`DELETE FROM providers WHERE id=?`,
	} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetRefreshResult records the result of a catalogue refresh.
func (s *Store) SetRefreshResult(id int64, at int64, errText string) error {
	if errText != "" {
		_, err := s.DB.Exec(`UPDATE providers SET refresh_error=? WHERE id=?`, errText, id)
		return err
	}
	_, err := s.DB.Exec(`UPDATE providers SET last_refresh=?, refresh_error='' WHERE id=?`, at, id)
	return err
}
