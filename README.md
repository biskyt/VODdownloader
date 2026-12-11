# VOD Downloader

VOD Downloader is a small web app that browses the movie and series catalogue of an IPTV provider and downloads files to your Plex, Jellyfin or Kodi library. It runs as one Docker container and works well on a Raspberry Pi.

Use it in the same way as Sonarr and Radarr, but for IPTV video-on-demand.

## Features

- **More than one provider.** Add Xtream Codes accounts and M3U playlists. Switch between them from the header.
- **Fast, complete search.** The app keeps a local copy of each catalogue in SQLite with full-text search. A search returns all matches in a few milliseconds, with movies and series in separate groups. Each result shows its category, so you can see the difference between, for example, the English and the German version of a movie.
- **Browse by category**, sorted by name or by date added.
- **Detail pages** for movies and series, with plot, cast, seasons and episodes.
- **Season and episode selection.** Tick a season to select all its missing episodes, or tick single episodes.
- **Library markers.** Posters and episodes that are already on disk get a badge. The app also finds files from Sonarr and Radarr.
- **Managed queue.** Series download in season and episode order. Movies download in the order that you added them. You can pause, resume, cancel, retry and move items to the top, and pause the whole queue.
- **Parallel downloads up to the provider limit.** Set the number of connections for each provider. The default is 1.
- **Automatic retries** with exponential back-off. Partial files continue from the last byte (HTTP Range), also after a restart.
- **Forced subtitles.** When the provider lists forced subtitle files, the app downloads them next to the video (`name.en.forced.srt`).
- **Open permissions.** All files and folders get mode `777`.
- **Play in the browser or in VLC.** Movies and episodes have a Play button. The server fetches the stream from the provider and passes it on, so the traffic uses the server's network (for example your VPN). Browsers play MP4 files with H.264 video and AAC audio. Many MKV, HEVC and AC3 files do not play in a browser. For these, use **Copy URL**, **Download .m3u** or **Open in VLC**. The stream URL does not contain your provider password. Files that are already in your library play from the disk.
- **Shared connection limit.** A stream uses one provider connection, in the same way as a download. When no connection is free, the app asks if it can pause a download. The download continues from the same point about one minute after the stream stops.
- **VPN check.** The header shows the external IP address and country of the container, for example `134.23.4.67 - FR`. A green shield shows when the address is a VPN, proxy or data-centre address. The app asks ip-api.com first, then ipinfo.io, ipwho.is and ipapi.co if a service fails or refuses the request. The result is kept for 10 minutes. Click the address to check again.

## Library layout

| Type | Path |
|------|------|
| TV shows | `{TV folder}/{Series}/Season 01/S01E02.mkv` |
| Movies | `{Movie folder}/{Name (Year)}/{Name (Year)}.mkv` |

The default folders are `/mediaroot/tvshows` and `/mediaroot/movies`. You can change them in **Settings**.

During a download, the file has the extension `.part`, for example `S01E02.mkv.part`. Plex, Sonarr and Radarr ignore this extension. When the download is complete, the app first gets the forced subtitles, then renames the file in the same folder. The rename is instant and never copies data. When you cancel or remove a download, the app deletes its partial files. It also deletes the folders that this leaves empty, up to the library folder. A folder that contains a file always stays.

Providers often add a prefix to titles, for example `EN - ` or `|DE|`. The app removes these prefixes from folder and file names. You can change the pattern in **Settings**.

## Run with Docker Compose

The image supports `linux/amd64`, `linux/arm64` and `linux/arm/v7` (Raspberry Pi 2 and later).

```yaml
services:
  voddownloader:
    image: ghcr.io/biskyt/voddownloader:latest
    container_name: voddownloader
    environment:
      - TZ=Europe/London
    ports:
      - 6789:6789
    volumes:
      - ./config:/config
      - /path/to/media:/mediaroot
    restart: unless-stopped
```

Open `http://<host>:6789`, go to **Settings**, and add a provider.

- Mount the same host folder to `/mediaroot` that your Sonarr, Radarr and Plex containers use. Then all containers use the same paths.
- Use one mount for the parent folder, not separate mounts for TV shows and movies. In Docker, a move between two mounts is a copy, also on the same disk.
- Keep `/config` on a local disk. The SQLite database can become corrupt on an SMB or NFS share.

### With a VPN container

You can send all provider traffic through a VPN container (for example Gluetun). Set `network_mode: "service:vpn"` and publish the web UI port on the VPN service, not on VOD Downloader. Refer to [`docker-compose.example.yml`](docker-compose.example.yml).

- If port 6789 is already in use in the VPN network, set `PORT` to a different value and publish that port on the VPN service.
- If the VPN container has its own firewall, make sure that it accepts the web UI port from your LAN.

### Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `6789` | The web UI port. |
| `LISTEN` | `:$PORT` | The full listen address, for example `127.0.0.1:6789`. |
| `DATA_DIR` | `/config` | The folder for the database. |
| `TV_DIR` | `/mediaroot/tvshows` | The first value of the TV shows folder. After the first start, use **Settings**. |
| `MOVIE_DIR` | `/mediaroot/movies` | The first value of the movies folder. After the first start, use **Settings**. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `TZ` | UTC | The time zone. |

### Security

The web UI has no login. The database in `/config` contains your provider passwords. Use the app only on a trusted network, or put it behind a reverse proxy that does authentication.

## Providers

- **Xtream Codes:** enter the server URL (for example `http://provider.example:8080`), your user name and your password. You can also paste a `player_api.php` or `get.php` URL.
- **M3U:** enter a playlist URL or a file path in the container. The app reads movie and series entries and ignores live channels. An entry is a series episode when its title has an `S01E02` code.

Use **Test connection** before you save. The catalogue loads after you save. It refreshes every 24 hours by default.

Some providers refuse unknown clients. The app sends a VLC user agent by default. You can change the user agent for each provider.

## Development

You need Go 1.26 and Node.js 22.

```bash
cd web && npm install && npm run build
```

```bash
go run ./cmd/voddownloader -data ./data
```

The repository has a mock Xtream server with a generated catalogue for development:

```bash
go run ./cmd/mockxtream -listen :8090
```

Add a provider with URL `http://localhost:8090`, user name `demo` and password `demo`.

For front-end development with hot reload, run the Go server, then run `npm run dev` in `web/`. Vite sends API calls to port 6789.

Run the tests:

```bash
go test -race ./...
```

### Project structure

| Path | Contents |
|------|----------|
| `cmd/voddownloader` | The app entry point. |
| `cmd/mockxtream` | The mock Xtream server for development. |
| `internal/provider` | Xtream Codes client and M3U parser. |
| `internal/catalog` | Catalogue refresh, search, browse, details and library markers. |
| `internal/downloader` | The download queue and download manager. |
| `internal/naming` | Title clean-up and Plex/Kodi paths. |
| `internal/store` | SQLite schema and settings. |
| `internal/api` | HTTP API and static file server. |
| `web` | Svelte 5 front end, embedded in the binary. |

## Roadmap

- Scheduled TV recording, with a TV guide (EPG), single recordings and series recordings.
- Monitor series for new episodes and download them automatically.
- TMDB integration for better metadata and posters.
- A calendar of upcoming episodes.
- Notifications (ntfy, Discord, webhook) and a Plex, Jellyfin or Kodi library refresh after a download.
- A bandwidth limit and a download time window.
