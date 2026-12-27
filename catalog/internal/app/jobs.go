package app

// The scheduled tasks StreamISO has (see Scheduler), with their own triggers.

import (
	"context"
	"errors"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// The tasks' ids.
const (
	TaskScan     = "scan"     // scan the libraries and read each DVD's IFO files
	TaskMetadata = "metadata" // refresh what TMDB says of every disc, people's photos included
	TaskThumbs   = "thumbs"   // make the chapters' stills still missing
	TaskAvatars  = "avatars"  // make the avatars' gallery from the films and series of the library
	TaskCleanup  = "cleanup"  // delete the downloaded images no disc uses any more
	TaskBackup   = "backup"   // copy the database
	TaskOptimize = "optimize" // compact the database
	TaskUpdates  = "updates"  // look for a newer StreamISO
	TaskActivity = "activity" // delete the activity log's lines older than the settings' days
	TaskSegments = "segments" // find the DVD titles' openings and end credits
)

// BackupsKept is how many backups of the database the backup task keeps.
const BackupsKept = 7

// TaskDeps is what the tasks work with.
type TaskDeps struct {
	Catalog  *Catalog
	DVD      ports.DVDMenus
	Metadata *Metadata
	Meta     ports.Metadata
	Thumbs   *Thumbs
	Segments *Segments
	Activity *ActivityLog
	Avatars  *Avatars
	Gallery  ports.Avatars
	Art      ports.ArtFiles
	Store    ports.TaskStore
	Releases ports.Releases
	// BackupDir is where the database's backups go.
	BackupDir string
	// LibrariesReady says whether every library's folders can be read now (a share may be away for a while).
	LibrariesReady func() bool
	Version        string
}

// Tasks are StreamISO's tasks, in the order the settings list them.
func Tasks(d TaskDeps) []TaskDef {
	every := func(hours int) domain.TaskTrigger {
		return domain.TaskTrigger{Kind: domain.TriggerInterval, Hours: hours}
	}
	return []TaskDef{
		// The libraries are scanned when the server starts and every 30 seconds while someone uses it anyway.
		{ID: TaskScan, Triggers: []domain.TaskTrigger{every(6)}, Run: d.scan},
		{ID: TaskMetadata, Triggers: []domain.TaskTrigger{every(24 * 7)}, Run: d.Metadata.RefreshAll},
		// The first scan always counts as a change.
		{ID: TaskThumbs, Triggers: []domain.TaskTrigger{{Kind: domain.TriggerAfterScan}}, Run: d.Thumbs.Task},
		{ID: TaskSegments, Triggers: []domain.TaskTrigger{{Kind: domain.TriggerAfterScan}}, Run: d.Segments.Task},
		{ID: TaskAvatars, Triggers: []domain.TaskTrigger{every(24)}, Run: d.Avatars.Task},
		{ID: TaskCleanup, Triggers: []domain.TaskTrigger{every(24 * 7)}, Run: d.cleanup},
		{ID: TaskBackup, Triggers: []domain.TaskTrigger{{Kind: domain.TriggerDaily, At: "03:00"}}, Run: d.backup},
		{ID: TaskOptimize, Triggers: []domain.TaskTrigger{every(24 * 7)}, Run: d.optimize},
		{ID: TaskUpdates, Triggers: []domain.TaskTrigger{{Kind: domain.TriggerStartup}, every(24)}, Run: d.updates},
		{ID: TaskActivity, Triggers: []domain.TaskTrigger{every(24)}, Run: d.Activity.Task},
	}
}

// dvdLayout is the layout of a DVD image (not a Blu-ray), or nil.
func (d TaskDeps) dvdLayout(disc *domain.Disc) *domain.DVDLayout {
	if d.DVD == nil || disc.Kind != "dvd" || disc.Format == "bluray" {
		return nil
	}
	l, err := d.DVD.Layout(disc.Path)
	if err != nil {
		return nil
	}
	return l
}

// scan scans the libraries now and reads each DVD's IFO files (titles, chapters, extras, languages), which the
// disc page and the player otherwise read the first time they need them.
func (d TaskDeps) scan(ctx context.Context, progress func(float64)) (map[string]any, error) {
	discs := d.Catalog.Get(true).Values()
	dvds, unreadable := 0, 0
	for i, disc := range discs {
		if ctx.Err() != nil {
			break
		}
		progress(float64(i) / float64(len(discs)))
		if disc.Kind != "dvd" || disc.Format == "bluray" {
			continue
		}
		dvds++
		if d.dvdLayout(disc) == nil {
			unreadable++
		}
	}
	return map[string]any{"discs": len(discs), "dvds": dvds, "unreadable": unreadable}, nil
}

// cleanup deletes the downloaded images that nothing uses: those of discs no longer in the libraries, the photos
// of people on no disc's page, the stills a DVD no longer gets, and the pictures of avatars no longer in the gallery. It does nothing while a library's folder is
// away, or with no disc at all: a share not mounted would look like an empty library.
func (d TaskDeps) cleanup(ctx context.Context, progress func(float64)) (map[string]any, error) {
	if d.LibrariesReady != nil && !d.LibrariesReady() {
		return map[string]any{"skipped": "libraries_unavailable"}, nil
	}
	discs := d.Catalog.Current()
	if len(discs) == 0 {
		return map[string]any{"skipped": "no_discs"}, nil
	}
	present := map[string]*domain.Disc{}
	people := map[string]bool{}
	for _, disc := range discs {
		present[disc.ID] = disc
		for _, p := range objects(d.Meta.Read(disc.ID)["people"]) {
			people["person-"+compat.Str(p["id"])] = true
		}
	}
	avatars := map[string]bool{}
	if d.Gallery != nil {
		list, err := d.Gallery.ListAvatars()
		if err != nil {
			return nil, err
		}
		for _, a := range list {
			avatars["avatar-"+a.ID] = true
		}
	}
	files, err := d.Art.ArtFiles()
	if err != nil {
		return nil, err
	}
	stills := map[string]map[string]bool{} // a DVD's stills wanted, read once
	wanted := func(disc *domain.Disc, name string) bool {
		w, ok := stills[disc.ID]
		if !ok {
			if l := d.dvdLayout(disc); l != nil {
				w = map[string]bool{}
				for _, at := range thumbsWanted(l) {
					w[ThumbName(at.title, at.chapter)] = true
				}
			}
			stills[disc.ID] = w
		}
		return w == nil || w[name] // an image that cannot be read keeps its stills
	}
	removed, bytes := 0, int64(0)
	var failed error
	for i, f := range files {
		if ctx.Err() != nil {
			break
		}
		progress(float64(i) / float64(len(files)))
		var unused bool
		if disc := present[f.ID]; disc != nil {
			unused = IsThumbName(f.Name) && !wanted(disc, f.Name)
		} else if len(f.ID) > 7 && f.ID[:7] == "person-" {
			unused = !people[f.ID]
		} else if len(f.ID) > 7 && f.ID[:7] == "avatar-" {
			unused = !avatars[f.ID]
		} else {
			unused = f.ID != ""
		}
		if !unused {
			continue
		}
		if err := d.Art.RemoveArtFile(f); err != nil {
			failed = err
			continue
		}
		removed++
		bytes += f.Size
	}
	out := map[string]any{"files": removed, "bytes": bytes}
	if failed != nil {
		return out, errors.New("some files could not be deleted: " + failed.Error())
	}
	return out, nil
}

func (d TaskDeps) backup(ctx context.Context, progress func(float64)) (map[string]any, error) {
	name, err := d.Store.Backup(ctx, d.BackupDir, BackupsKept)
	if err != nil {
		return nil, err
	}
	return map[string]any{"file": name, "kept": BackupsKept}, nil
}

func (d TaskDeps) optimize(ctx context.Context, progress func(float64)) (map[string]any, error) {
	freed, err := d.Store.Optimize(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"bytes": freed}, nil
}

func (d TaskDeps) updates(ctx context.Context, progress func(float64)) (map[string]any, error) {
	latest, url, err := d.Releases.Latest()
	if err != nil {
		return nil, err
	}
	return map[string]any{"current": d.Version, "latest": latest, "url": url,
		"newer": domain.NewerVersion(latest, d.Version)}, nil
}
