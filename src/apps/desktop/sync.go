package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/store"
	"github.com/acoradd/otter/src/internal/syncdir"
)

// EventSyncStatus carries a SyncStatus when a synced workspace was synced.
const EventSyncStatus = "sync.status"

// Codes of the synced folder.
const (
	// CodeSyncFolderNotEmpty: the folder holds files but no Otter collection.
	CodeSyncFolderNotEmpty apperr.Code = "SYNC_FOLDER_NOT_EMPTY"
	// CodeSyncNotCollection: "Open a folder" needs an Otter collection.
	CodeSyncNotCollection apperr.Code = "SYNC_NOT_A_COLLECTION"
	// CodeSyncFolderMissing: the linked folder is not there (moved, unmounted).
	CodeSyncFolderMissing apperr.Code = "SYNC_FOLDER_MISSING"
	// CodeSyncFailed: reading or writing the folder failed.
	CodeSyncFailed apperr.Code = "SYNC_FAILED"
)

// SyncStatus is how a workspace stands with its synced folder.
type SyncStatus struct {
	WorkspaceID int64 `json:"workspaceId"`
	// Path is the folder, "" when the workspace is not synced.
	Path string `json:"path"`
	// Error is the code of the last failure, "" when the last sync worked.
	Error string `json:"error"`
	// Problems are files that cannot be read (conflict markers…).
	Problems []syncdir.Problem `json:"problems"`
	// Conflicts are files changed both in Otter and on disk: the disk won.
	Conflicts []string `json:"conflicts"`
	// What the last sync took from the disk.
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Moved   int `json:"moved"`
	Deleted int `json:"deleted"`
	// At is when it last synced (Unix ms).
	At int64 `json:"at"`
}

// SyncFolderChoice is a folder picked for a workspace, and what it holds.
type SyncFolderChoice struct {
	// Path is "" when the user cancelled.
	Path string `json:"path"`
	// Kind: empty, collection (an Otter collection: it replaces the
	// workspace's content), other (files, no collection: refused).
	Kind string `json:"kind"`
	// Name of the collection, for kind collection.
	Name string `json:"name"`
}

// SyncService keeps workspaces in step with their synced folder
// (docs/adr/0008-synced-folder.md): what changes in Otter is written,
// what changes on disk (a pull, a branch switch) is applied.
type SyncService struct {
	db      *store.DB
	emit    func(string, any)
	now     func() time.Time
	dialogs Dialogs
	// delay groups the changes of a moment into one sync.
	delay time.Duration

	mu      sync.Mutex
	status  map[int64]SyncStatus
	linked  map[int64]string
	timers  map[int64]*time.Timer
	locks   map[int64]*sync.Mutex
	watcher *fsnotify.Watcher
}

func NewSyncService(db *store.DB, emit func(string, any), now func() time.Time, dialogs Dialogs) *SyncService {
	return &SyncService{
		db: db, emit: emit, now: now, dialogs: dialogs, delay: 300 * time.Millisecond,
		status: map[int64]SyncStatus{}, linked: map[int64]string{}, timers: map[int64]*time.Timer{}, locks: map[int64]*sync.Mutex{},
	}
}

// start syncs every linked workspace and watches their folders. Changes
// made while Otter was closed are taken in now.
func (s *SyncService) start(ctx context.Context) {
	linked, err := s.db.SyncedWorkspaces(ctx)
	if err != nil {
		slog.Error("synced folders", "err", err)
		return
	}
	if w, err := fsnotify.NewWatcher(); err == nil {
		s.watcher = w
		go s.watch(ctx)
	} else {
		slog.Error("watching folders", "err", err)
	}
	s.mu.Lock()
	for ws, p := range linked {
		s.linked[ws] = p
	}
	s.mu.Unlock()
	for ws := range linked {
		go func() { _, _ = s.Sync(ctx, ws) }()
	}
}

// notify is told of every event Otter emits: a change to a synced
// workspace is written to its folder, a moment later.
func (s *SyncService) notify(name string, data any) {
	ws := int64(0)
	ctx := context.Background()
	switch name {
	case EventTreeChanged:
		if c, ok := data.(TreeChange); ok {
			ws = c.WorkspaceID
		}
	case EventRequestChanged:
		if id, ok := data.(int64); ok {
			if r, err := s.db.Request(ctx, id); err == nil {
				ws = r.WorkspaceID
			}
		}
	case EventFolderChanged:
		if id, ok := data.(int64); ok {
			if f, err := s.db.Folder(ctx, id); err == nil {
				ws = f.WorkspaceID
			}
		}
	case EventEnvironmentChanged, EventWorkspacesChanged:
		ws, _ = data.(int64)
	}
	if ws != 0 {
		s.schedule(ws)
	}
}

// schedule syncs a linked workspace after the delay; changes meanwhile
// push it back.
func (s *SyncService) schedule(ws int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.linked[ws]; !ok {
		return
	}
	if t := s.timers[ws]; t != nil {
		t.Reset(s.delay)
		return
	}
	s.timers[ws] = time.AfterFunc(s.delay, func() {
		s.mu.Lock()
		delete(s.timers, ws)
		s.mu.Unlock()
		_, _ = s.Sync(context.Background(), ws)
	})
}

func (s *SyncService) lock(ws int64) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.locks[ws]
	if l == nil {
		l = &sync.Mutex{}
		s.locks[ws] = l
	}
	return l
}

// GetSyncStatus returns how a workspace stands with its synced folder.
func (s *SyncService) GetSyncStatus(ctx context.Context, workspaceID int64) (SyncStatus, error) {
	s.mu.Lock()
	st, ok := s.status[workspaceID]
	s.mu.Unlock()
	if ok {
		return st, nil
	}
	p, err := s.db.SyncPath(ctx, workspaceID)
	if err != nil {
		return SyncStatus{}, err
	}
	return SyncStatus{WorkspaceID: workspaceID, Path: p, Problems: []syncdir.Problem{}, Conflicts: []string{}}, nil
}

// ChooseSyncFolder asks for a folder and says what it holds.
func (s *SyncService) ChooseSyncFolder() (SyncFolderChoice, error) {
	dir, err := s.dialogs.ChooseDirectory("")
	if err != nil || dir == "" {
		return SyncFolderChoice{}, err
	}
	return inspect(dir)
}

func inspect(dir string) (SyncFolderChoice, error) {
	c := SyncFolderChoice{Path: dir}
	switch {
	case syncdir.IsCollection(dir):
		c.Kind = "collection"
		if data, err := os.ReadFile(filepath.Join(dir, syncdir.RootFile)); err == nil {
			if doc, err := syncdir.DecodeRoot(data); err == nil {
				c.Name = doc.Name
			}
		}
	default:
		empty, err := syncdir.IsEmpty(dir)
		if err != nil {
			return SyncFolderChoice{}, apperr.Wrap(CodeSyncFailed, err)
		}
		c.Kind = "other"
		if empty {
			c.Kind = "empty"
		}
	}
	return c, nil
}

// LinkFolder syncs a workspace with a folder. An empty folder receives the
// collection; a folder holding an Otter collection replaces the
// workspace's content (the frontend asked first); other folders are
// refused (SYNC_FOLDER_NOT_EMPTY).
func (s *SyncService) LinkFolder(ctx context.Context, workspaceID int64, dir string) (SyncStatus, error) {
	c, err := inspect(dir)
	if err != nil {
		return SyncStatus{}, err
	}
	if c.Kind == "other" {
		return SyncStatus{}, apperr.New(CodeSyncFolderNotEmpty)
	}
	if err := s.db.SetSyncPath(ctx, workspaceID, dir); err != nil {
		return SyncStatus{}, err
	}
	if c.Kind == "collection" {
		// The database as the base: the folder's version of everything wins.
		if err := s.baseFromDatabase(ctx, workspaceID); err != nil {
			return SyncStatus{}, err
		}
	}
	s.mu.Lock()
	s.linked[workspaceID] = dir
	s.mu.Unlock()
	return s.Sync(ctx, workspaceID)
}

// baseFromDatabase records the database's rendering as the base, so that
// the next sync takes the disk's version of every file.
func (s *SyncService) baseFromDatabase(ctx context.Context, ws int64) error {
	files, err := s.render(ctx, ws)
	if err != nil {
		return err
	}
	set := make([]store.SyncFile, len(files))
	for i, f := range files {
		set[i] = store.SyncFile{Path: f.Path, UID: f.UID, MTime: -1, Size: -1, Hash: syncdir.Hash(f.Data)}
	}
	return s.db.UpdateSyncFiles(ctx, ws, set, nil)
}

// UnlinkFolder stops syncing a workspace: the folder stays as it is.
func (s *SyncService) UnlinkFolder(ctx context.Context, workspaceID int64) error {
	if err := s.db.SetSyncPath(ctx, workspaceID, ""); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.linked, workspaceID)
	st := SyncStatus{WorkspaceID: workspaceID, Problems: []syncdir.Problem{}, Conflicts: []string{}}
	s.status[workspaceID] = st
	s.mu.Unlock()
	s.emit(EventSyncStatus, st)
	return nil
}

// OpenFolder asks for a folder holding an Otter collection and opens it as
// a new workspace synced with it. It returns the workspace's ID, 0 when the
// user cancelled.
func (s *SyncService) OpenFolder(ctx context.Context) (int64, error) {
	dir, err := s.dialogs.ChooseDirectory("")
	if err != nil || dir == "" {
		return 0, err
	}
	c, err := inspect(dir)
	if err != nil {
		return 0, err
	}
	if c.Kind != "collection" {
		return 0, apperr.New(CodeSyncNotCollection)
	}
	name := c.Name
	if strings.TrimSpace(name) == "" {
		name = filepath.Base(dir)
	}
	ws, err := s.db.CreateWorkspace(ctx, name)
	if err != nil {
		return 0, err
	}
	if _, err := s.LinkFolder(ctx, ws, dir); err != nil {
		return ws, err
	}
	s.emit(EventWorkspacesChanged, ws)
	return ws, nil
}

func (s *SyncService) render(ctx context.Context, ws int64) ([]syncdir.File, error) {
	if err := s.db.FillUIDs(ctx, ws); err != nil {
		return nil, err
	}
	c, err := s.db.ExportCollection(ctx, ws, 0, false)
	if err != nil {
		return nil, err
	}
	return syncdir.Render(syncdir.Tree{Name: c.Name, Root: c.Root, Envs: c.Environments}), nil
}

// Sync brings a workspace and its folder in step now.
func (s *SyncService) Sync(ctx context.Context, workspaceID int64) (SyncStatus, error) {
	l := s.lock(workspaceID)
	l.Lock()
	defer l.Unlock()
	dir, err := s.db.SyncPath(ctx, workspaceID)
	if err != nil {
		return SyncStatus{}, err
	}
	st := SyncStatus{WorkspaceID: workspaceID, Path: dir, Problems: []syncdir.Problem{}, Conflicts: []string{}, At: s.now().UnixMilli()}
	if dir == "" {
		return st, nil
	}
	err = s.sync(ctx, workspaceID, dir, &st)
	if err != nil {
		st.Error = string(apperr.CodeOf(err))
		slog.Warn("sync", "workspace", workspaceID, "err", err)
		if !errors.Is(err, fs.ErrNotExist) && apperr.CodeOf(err) == apperr.Internal {
			slog.Error("sync", "workspace", workspaceID, "err", err)
			st.Error = string(CodeSyncFailed)
		}
	}
	s.mu.Lock()
	s.status[workspaceID] = st
	s.mu.Unlock()
	s.emit(EventSyncStatus, st)
	s.watchTree(dir)
	return st, nil
}

// sync runs passes until nothing comes from the disk any more (an apply
// can call for files to be written back: names normalized, uids given).
func (s *SyncService) sync(ctx context.Context, ws int64, dir string, st *SyncStatus) error {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return apperr.New(CodeSyncFolderMissing)
	}
	for pass := 0; pass < 3; pass++ {
		files, err := s.render(ctx, ws)
		if err != nil {
			return err
		}
		base, err := s.db.SyncFiles(ctx, ws)
		if err != nil {
			return err
		}
		disk, err := syncdir.Scan(dir, base)
		if err != nil {
			return apperr.Wrap(CodeSyncFailed, err)
		}
		plan := syncdir.MakePlan(syncdir.Input{Base: base, Disk: disk, DB: files, NewUID: store.NewUID})

		var set []store.SyncFile // only rows that change: 10 000 files, one save
		written := map[string]bool{}
		for _, f := range plan.Write {
			sf, err := syncdir.WriteFile(dir, f)
			if err != nil {
				return apperr.Wrap(CodeSyncFailed, err)
			}
			set = append(set, sf)
			written[f.Path] = true
		}
		for _, r := range plan.Remove {
			if err := syncdir.RemoveFile(dir, r); err != nil {
				return apperr.Wrap(CodeSyncFailed, err)
			}
		}
		for p, f := range plan.Final {
			if plan.Keep[p] || written[p] {
				continue
			}
			if d, ok := disk[p]; ok && d.Hash == syncdir.Hash(f.Data) {
				row := store.SyncFile{Path: p, UID: f.UID, MTime: d.MTime, Size: d.Size, Hash: d.Hash}
				if base[p] != row {
					set = append(set, row)
				}
				continue
			}
			if sf, err := syncdir.Stat(dir, f); err == nil {
				set = append(set, sf)
			}
		}
		var gone []string
		for p := range base {
			if _, ok := plan.Final[p]; !ok && !plan.Keep[p] {
				gone = append(gone, p)
			}
		}
		if err := s.db.UpdateSyncFiles(ctx, ws, set, gone); err != nil {
			return err
		}
		st.Problems = append(st.Problems, plan.Problems...)
		st.Conflicts = append(st.Conflicts, plan.Conflicts...)

		if !plan.FromDisk && !plan.RootChanged && !plan.EnvsChanged {
			return nil
		}
		contents := make(map[string][]byte, len(plan.Final))
		for p, f := range plan.Final {
			contents[p] = f.Data
		}
		tree, problems := syncdir.Build(contents)
		st.Problems = append(st.Problems, problems...)
		if plan.FromDisk {
			ch, err := s.db.ApplySync(ctx, ws, tree.Root, plan.Changed)
			if err != nil {
				return err
			}
			st.Added, st.Updated, st.Moved, st.Deleted = st.Added+ch.Added, st.Updated+ch.Updated, st.Moved+ch.Moved, st.Deleted+ch.Deleted
			if len(ch.Folders) > 0 {
				s.emit(EventTreeChanged, TreeChange{WorkspaceID: ws, FolderIDs: ch.Folders})
			}
			for _, id := range ch.Requests {
				s.emit(EventRequestChanged, id)
			}
		}
		if plan.EnvsChanged {
			if err := s.db.ApplyEnvironments(ctx, ws, tree.Envs); err != nil {
				return err
			}
			s.emit(EventEnvironmentChanged, ws)
		}
		if plan.RootChanged && strings.TrimSpace(tree.Name) != "" {
			if w, err := s.db.Workspace(ctx, ws); err == nil && w.Name != tree.Name {
				if err := s.db.RenameWorkspace(ctx, ws, tree.Name); err != nil {
					return err
				}
				s.emit(EventWorkspacesChanged, ws)
			}
		}
	}
	return nil
}

// watchTree watches the directories of a synced folder (not .git).
func (s *SyncService) watchTree(dir string) {
	if s.watcher == nil {
		return
	}
	_ = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.IsDir() {
			return nil
		}
		if p != dir && strings.HasPrefix(e.Name(), ".") {
			return filepath.SkipDir
		}
		_ = s.watcher.Add(p)
		return nil
	})
}

// watch turns changes on disk into syncs of the workspace they belong to.
func (s *SyncService) watch(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			_ = s.watcher.Close()
			return
		case err, ok := <-s.watcher.Errors:
			if !ok {
				return
			}
			slog.Warn("watching folders", "err", err)
		case e, ok := <-s.watcher.Events:
			if !ok {
				return
			}
			if strings.HasPrefix(filepath.Base(e.Name), ".") {
				continue // .git, our temporary files
			}
			s.mu.Lock()
			var ws int64
			for id, dir := range s.linked {
				if e.Name == dir || strings.HasPrefix(e.Name, dir+string(filepath.Separator)) {
					ws = id
				}
			}
			s.mu.Unlock()
			if ws != 0 {
				s.schedule(ws)
			}
		}
	}
}
