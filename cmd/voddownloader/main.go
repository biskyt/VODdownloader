// Command voddownloader is a web app that browses IPTV VOD catalogues and
// downloads movies and series to a Plex/Kodi library.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	// Time zone data in the binary, so that TZ works in a small image.
	_ "time/tzdata"

	"github.com/biskyt/voddownloader/internal/api"
	"github.com/biskyt/voddownloader/internal/catalog"
	"github.com/biskyt/voddownloader/internal/downloader"
	"github.com/biskyt/voddownloader/internal/naming"
	"github.com/biskyt/voddownloader/internal/netinfo"
	"github.com/biskyt/voddownloader/internal/store"
	"github.com/biskyt/voddownloader/web"
)

var version = "dev"

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	defAddr := ":" + env("PORT", "6789")
	addr := flag.String("listen", env("LISTEN", defAddr), "HTTP listen address (or set PORT)")
	dataDir := flag.String("data", env("DATA_DIR", "/config"), "folder for the database")
	logLevel := flag.String("log-level", env("LOG_LEVEL", "info"), "debug, info, warn or error")
	flag.Parse()

	var lvl slog.Level
	_ = lvl.UnmarshalText([]byte(strings.ToUpper(*logLevel)))
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})))

	// New files must get mode 0777. The app also sets the mode explicitly.
	syscall.Umask(0)

	st, err := store.Open(filepath.Join(*dataDir, "voddownloader.db"))
	if err != nil {
		slog.Error("open database", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	// Environment values set the first defaults for the library folders.
	for key, envKey := range map[string]string{store.SettingTVDir: "TV_DIR", store.SettingMovieDir: "MOVIE_DIR"} {
		if v := os.Getenv(envKey); v != "" {
			if _, err := st.DB.Exec(`INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)`, key, v); err != nil {
				slog.Warn("set default", "key", key, "err", err)
			}
		}
	}
	if err := naming.SetPrefixPattern(st.Setting(store.SettingStripPrefix)); err != nil {
		slog.Warn("invalid title prefix pattern, prefixes are not removed", "err", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cat := catalog.New(st)
	dl := downloader.New(st)
	go cat.Scheduler(ctx)
	dlDone := make(chan struct{})
	go func() { dl.Run(ctx); close(dlDone) }()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           (&api.Server{St: st, Cat: cat, DL: dl, Net: netinfo.New(), Static: web.Dist(), Version: version}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	slog.Info("VOD Downloader started", "version", version, "listen", *addr, "data", *dataDir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("http server", "err", err)
		os.Exit(1)
	}
	<-dlDone
	slog.Info("stopped")
}
