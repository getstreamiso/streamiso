// StreamISO's catalog service.
//
// Scans the libraries' folders for DVD and Blu-ray images (.iso) and audio CD images (.cue + .bin), builds the library with
// covers (custom cover > image next to the disc > TMDB or the Cover Art Archive > generated placeholder),
// and stores the user's edits in DATA_DIR/streamiso.db (SQLite), tied to a fingerprint of each image so
// renaming or moving a file does not lose them.
//
// To play a disc it writes the image's path to a session's state file that the player container (libVLC, with
// no window) watches, and drives it through that session's VLC-style remote-control port. The player plays a
// disc in each of its sessions at once (as many as the settings say). The player streams the picture
// over WebRTC, and as plain HLS video for TVs whose WebRTC cannot connect.
//
// This file only puts the pieces together: the adapters (internal/adapters) behind the ports
// (internal/ports), the use cases (internal/app) and the HTTP API (internal/httpapi).
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // the time zones, for TZ (the scheduled tasks' times of day): the image has none

	"streamiso/internal/adapters/characters"
	"streamiso/internal/adapters/discovery"
	"streamiso/internal/adapters/dlna"
	"streamiso/internal/adapters/fsstore"
	"streamiso/internal/adapters/fswatch"
	"streamiso/internal/adapters/jellyfin"
	"streamiso/internal/adapters/lrclib"
	"streamiso/internal/adapters/media"
	"streamiso/internal/adapters/musicbrainz"
	"streamiso/internal/adapters/omdb"
	"streamiso/internal/adapters/playerapi"
	"streamiso/internal/adapters/releases"
	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/adapters/tmdb"
	"streamiso/internal/adapters/vlc"
	"streamiso/internal/adapters/wiki"
	"streamiso/internal/app"
	"streamiso/internal/compat"
	"streamiso/internal/config"
	"streamiso/internal/domain"
	"streamiso/internal/httpapi"
	"streamiso/internal/logbook"
	"streamiso/internal/ports"
)

func main() {
	started := time.Now()
	log.SetFlags(log.LstdFlags)
	if len(os.Args) > 1 && os.Args[1] == "ssdp" {
		runSSDP() // DLNA's SSDP alone, on the host's network (see ssdp.go)
		return
	}
	// the last lines of the log, for the dashboard's recent problems (they still go to stderr)
	book := logbook.New(1000, os.Stderr)
	log.SetOutput(book)
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	store := fsstore.New(cfg)
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatalf("The data folder %s: %v", cfg.DataDir, err)
	}
	// a backup restored from the settings waits for this start to replace the database
	restored, err := sqlitestore.ApplyRestore(cfg.DBFile)
	if err != nil {
		log.Fatalf("The database: %v", err)
	} else if restored {
		log.Printf("The database was restored from a backup: everyone logs in again")
	}
	db, err := sqlitestore.Open(cfg.DBFile)
	if err != nil {
		log.Fatalf("The database: %v", err)
	}
	defer db.Close()
	if restored {
		if err := db.ForgetLogins(); err != nil {
			log.Fatalf("The database: ending the backup's logins: %v", err)
		}
	}
	if err := db.RecordRestore(cfg.DBFile); err != nil {
		log.Printf("WARNING: The activity log's line of the restore: %v", err)
	}
	// The settings screen's values: the first start stores the defaults (fitted to this machine's CPU).
	settings, err := app.NewSettings(db, store.PlayerSettings(), cfg.Initial)
	if err != nil {
		log.Fatalf("The settings: %v", err)
	}
	movies := &tmdb.Client{API: cfg.TMDBAPI, ImageURL: cfg.TMDBImg, Key: func() string { return settings.Get().TMDBKey }}
	music := &musicbrainz.Client{URL: cfg.MBURL, CAAURL: cfg.CAAURL, Contact: func() string { return settings.Get().MBContact }}

	// The libraries are chosen on the settings screen, among the folders inside MediaRoot.
	settings.LimitFolders(cfg.MediaRoot)
	catalog := app.NewCatalog(media.New(func() []domain.Library { return settings.Get().Libraries }))
	metadata := app.NewMetadata(func() app.MetadataConfig {
		s := settings.Get()
		return app.MetadataConfig{TMDBKey: s.TMDBKey, TMDBLanguage: s.TMDBLanguage, MBContact: s.MBContact,
			Order: s.SourceOrder, TVDBEpisodeOrder: s.TVDBEpisodeOrder}
	}, movies, music, store.Metadata(), db.Library(), store.Covers(), catalog)
	// The disc page's logos and backdrops from fanart.tv, its ratings from OMDb, and a series' synopsis and
	// episodes from TVDB, each with the admin's key.
	fanart := &characters.Fanart{API: cfg.FanartAPI, Key: func() string { return settings.Get().FanartKey }}
	tvdb := &characters.TVDB{API: cfg.TVDBAPI, Artwork: cfg.TVDBArt, Key: func() string { return settings.Get().TVDBKey },
		PIN: func() string { return settings.Get().TVDBPIN }}
	metadata.UseExtras(fanart, &omdb.Client{API: cfg.OMDbAPI, Key: func() string { return settings.Get().OMDbKey }},
		tvdb, &characters.Images{})
	library := app.NewLibrary(db.Library(), store.Metadata(), db.UserDiscs(), store.Covers(), catalog, metadata)
	library.UseLibraries(func() []domain.Library { return settings.Get().Libraries })
	// the artist and album pages: MusicBrainz, and Wikipedia's articles and pictures
	musicPages := app.NewMusic(catalog, store.Metadata(), store.Covers(), music, wiki.New(), func() string { return settings.Get().TMDBLanguage })
	musicPages.UseLyrics(&lrclib.Client{URL: "https://lrclib.net"})
	accounts := app.NewAccounts(db)
	accounts.UseJellyfin(jellyfin.New(), settings.Get)
	// The activity log: the logins, the discs played, the edits and the administrators' changes.
	activity := app.NewActivityLog(db, db, func() int { return settings.Get().ActivityDays })
	accounts.UseActivity(activity)
	if accounts.SetupNeeded() {
		log.Printf("No account yet: open StreamISO in a browser to set it up")
	}
	admin := func() string { _, admin := cfg.PlayerPasswords(); return admin }
	bluray := playerapi.NewBluray(cfg.PlayerInternalURL, admin)
	dvd := &media.Discs{DVD: &media.DVDReader{MenuLanguage: func() string { return settings.Get().DVDMenuLanguage }},
		Bluray: bluray, BlurayStills: bluray, BluraySound: bluray, IsBluray: media.IsBluray}
	// The player's sessions, each with its own state files, remote-control port and plain video.
	var segments *app.Segments // made below, once the chapters' reader is
	sessions := app.NewPlayerSessions(func() int { return settings.Get().PlayerSessions }, func(n int) *app.Playback {
		video := playerapi.New(filepath.Join(cfg.HLSDir, strconv.Itoa(n)), cfg.PlayerInternalURL+"/"+strconv.Itoa(n), admin)
		p := app.NewPlayback(vlc.New(cfg.VLCHost, cfg.VLCPort+n-1, 2*time.Second), store.Session(n), db.UserDiscs(),
			store.Covers(), video, catalog, library)
		p.UseScreen(video, func() (disc, bluray [2]int) { return settings.Get().Screens() })
		p.UseAudience(video.Watched)
		p.UseAutoNext(func() bool { return settings.Get().AutoplayNext })
		p.UseActivity(activity)
		p.ShareStatus(400 * time.Millisecond)
		p.UseDVDMenus(dvd)
		p.UseSegments(func(disc string, title int) (domain.Segment, bool) { return segments.For(disc, title) })
		return p
	})
	library.UsePlaying(sessions.OpenedBy)
	go func() { // a disc left open (a closed tab, a TV turned off) does not play on for nobody
		for range time.Tick(30 * time.Second) {
			sessions.CloseUnwatched(app.UnwatchedTimeout)
		}
	}()
	library.UseDVD(dvd) // a DVD's page lists its titles and chapters
	var frames ports.Frames
	if f := media.NewFrames(); f != nil {
		dvd.DVDStills = f
		frames = dvd
	} else {
		log.Printf("WARNING: No ffmpeg: the chapters get no thumbnails")
	}
	thumbs := app.NewThumbs(frames, dvd, store.Covers(), catalog)
	// the openings and end credits of the titles, from their sound (ffmpeg)
	var sound ports.Sound
	if f, ok := dvd.DVDStills.(*media.FFmpegFrames); ok {
		dvd.DVDSound = f
		sound = dvd
	}
	segments = app.NewSegments(catalog, dvd, sound, store.Metadata(), db)
	thumbs.Name = func(d *domain.Disc) string { return compat.Str(library.ShownTitle(d)) }
	library.UseThumbs(thumbs)
	// The avatars' gallery: actors from TMDB, cartoon characters from AniList, TVDB and fanart.tv.
	avatars := app.NewAvatars(db, movies, metadata.TMDB, store.Metadata(), catalog, store.Covers(), &characters.Images{},
		&characters.AniList{API: cfg.AniListAPI},
		tvdb, fanart)
	avatars.UseOrder(func() []string { return settings.Get().SourceOrder.Characters })
	// The scheduled tasks (the settings' Scheduled tasks), with what they work with.
	tasks := app.NewScheduler(db)
	for _, t := range app.Tasks(app.TaskDeps{Catalog: catalog, DVD: dvd, Metadata: metadata, Meta: store.Metadata(),
		Thumbs: thumbs, Segments: segments, Activity: activity, Avatars: avatars, Gallery: db, Art: store.Covers(), Store: db, Version: config.Version,
		Releases:  &releases.Client{API: cfg.GitHubAPI, Repo: "getstreamiso/streamiso"},
		BackupDir: filepath.Join(cfg.DataDir, "backups"),
		LibrariesReady: func() bool {
			for _, l := range settings.Get().Libraries {
				for _, f := range l.Folders {
					if _, err := os.Stat(f); err != nil {
						return false
					}
				}
			}
			return true
		}}) {
		tasks.Add(t)
	}
	// A file added, moved or deleted in a library: the scan task runs once the folders are still for a moment,
	// besides its schedule (not for a network share's changes made elsewhere: see fswatch).
	libraryFolders := func(s domain.Settings) []string {
		return append(s.Folders(domain.LibraryVideo), s.Folders(domain.LibraryMusic)...)
	}
	watcher, err := fswatch.New(func() { _ = tasks.Run(app.TaskScan) }, fswatch.Quiet)
	if err != nil {
		log.Printf("New files are found by the scheduled scan only: %v", err)
		watcher = nil
	}
	// The scans are far apart only while every folder is watched.
	watch := func(cur domain.Settings) {
		if watcher == nil {
			return
		}
		watcher.Set(libraryFolders(cur))
		if watcher.Partial() {
			catalog.SetRescan(app.RescanTTL)
		} else {
			catalog.SetRescan(app.WatchedRescanTTL)
		}
	}
	// After each scan: DVDs not looked up yet are looked up on TMDB (needs a key), CDs on MusicBrainz (no key);
	// after one that found a change, the tasks run after a scan (the chapters' thumbnails still to make), and
	// the folders are watched again: one that was away (a share mounted late, a disk off) and is back gets watched.
	catalog.OnScan = func(changed bool) {
		go metadata.EnrichAll()
		if changed {
			tasks.AfterScan()
			watch(settings.Get())
		}
	}
	go thumbs.Run()
	tasks.Start(context.Background())
	go catalog.Get(false) // the first scan now (it watches the folders), so the thumbnails start without waiting for a visit
	settings.OnChange(func(old, cur domain.Settings) {
		// Another TMDB key or language: look the discs up again (details in the new language).
		if old.TMDBKey != cur.TMDBKey || old.TMDBLanguage != cur.TMDBLanguage || old.MBContact != cur.MBContact {
			metadata.Forget()
			go metadata.EnrichAll()
		} else if old.FanartKey != cur.FanartKey || old.OMDbKey != cur.OMDbKey || old.TVDBKey != cur.TVDBKey ||
			old.TVDBPIN != cur.TVDBPIN || old.TVDBEpisodeOrder != cur.TVDBEpisodeOrder ||
			!reflect.DeepEqual(old.SourceOrder, cur.SourceOrder) {
			go metadata.EnrichAll() // the details are fetched again with the new sources (see Metadata.UseExtras)
		}
		// Other folders: scan them now, not at the next automatic rescan.
		if !domain.SameFolders(old, cur) {
			go catalog.Get(true)
			go watch(cur)
		}
	})

	if cfg.DiscoveryPort != 0 {
		// Apps find the server on the network by asking this port (see internal/adapters/discovery).
		conn, err := net.ListenPacket("udp", ":"+strconv.Itoa(cfg.DiscoveryPort))
		if err != nil {
			log.Printf("WARNING: Apps cannot find this server on the network (UDP port %d): %v", cfg.DiscoveryPort, err)
		} else {
			go func() {
				if err := discovery.Serve(conn, func() discovery.Answer {
					s := settings.Get()
					return discovery.Answer{Product: "StreamISO", Version: config.Version, ID: accounts.ServerID(),
						Name: s.ServerName, Port: cfg.PublicPort, Hosts: s.AllowedHosts}
				}); err != nil {
					log.Printf("Discovery stopped: %v", err)
				}
			}()
		}
	}

	api := httpapi.New(cfg, catalog, library, metadata, sessions, accounts, settings)
	api.UseTasks(tasks)
	api.UseActivity(activity)
	api.UseDashboard(book, started)
	api.UsePlayerEncoder(store.Encoder)
	api.UsePlayerLog(playerapi.New("", cfg.PlayerInternalURL, admin).Log)
	api.UseMusic(musicPages)
	api.UseDLNA(app.NewDLNAPlayer(sessions, library))
	if cfg.DLNA {
		// TVs find the server for their own player by SSDP (see internal/adapters/dlna).
		conn, err := net.ListenMulticastUDP("udp4", nil, dlna.Group)
		if err != nil {
			log.Printf("WARNING: DLNA: TVs cannot find this server (UDP port 1900): %v", err)
		} else {
			ssdp := &dlna.SSDP{Device: api.DLNADevice, On: func() bool { return api.DLNAUser() != nil }, Port: cfg.PublicPort}
			go func() {
				if err := ssdp.Serve(conn, time.Minute); err != nil {
					log.Printf("DLNA stopped: %v", err)
				}
			}()
		}
	}
	api.UseAvatars(avatars)
	api.UsePlaylists(app.NewPlaylists(db, catalog, library))
	addr := "0.0.0.0:" + cfg.Port
	srv := &http.Server{Addr: addr, Handler: api.Handler(), ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout: 2 * time.Minute}
	// A restore starts the server again: it stops answering (5 s for what is under way), closes the database
	// and runs itself anew, which puts the backup in place.
	restart, stopped := make(chan struct{}, 1), make(chan struct{})
	backupDir := filepath.Join(cfg.DataDir, "backups")
	api.UseBackups(backupDir, func(ctx context.Context) (string, error) {
		return db.Backup(ctx, backupDir, app.BackupsKept+1) // the copy before the restore, and the week's
	}, func() {
		select {
		case restart <- struct{}{}:
		default:
		}
	})
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt) // docker stop, Ctrl+C
	again := false
	go func() {
		select {
		case <-restart:
			again = true
		case s := <-stop:
			log.Printf("Stopping (%v)", s)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
		close(stopped)
	}()
	log.Printf("StreamISO catalog %s listening at http://%s", config.Version, addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Println(err)
		os.Exit(1)
	}
	<-stopped
	db.Close()
	if again {
		startAgain()
	}
}
