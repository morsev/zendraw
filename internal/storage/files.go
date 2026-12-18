package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxSceneBytes = 64 << 20 // 64 MiB to accommodate pasted screenshots

// FileMeta describes a canvas document in the ZenDraw project directory.
type FileMeta struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	UpdatedAt int64  `json:"updatedAt"`
}

// Index tracks all project files and the currently active file ID.
type Index struct {
	ActiveID string     `json:"activeId"`
	Files    []FileMeta `json:"files"`
}

// Store manages persistent ZenDraw project files on disk.
type Store struct {
	mu      sync.Mutex
	baseDir string
	files   string
	idxPath string
	index   Index
}

// NewStore opens or initializes a file store inside baseDir.
// If a legacy scene.json exists without an index, it is migrated to files/main.json.
func NewStore(baseDir string) (*Store, error) {
	filesDir := filepath.Join(baseDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		baseDir: baseDir,
		files:   filesDir,
		idxPath: filepath.Join(baseDir, "index.json"),
	}

	if data, err := os.ReadFile(s.idxPath); err == nil {
		if err := json.Unmarshal(data, &s.index); err == nil && len(s.index.Files) > 0 {
			if s.findIndex(s.index.ActiveID) < 0 {
				s.index.ActiveID = s.index.Files[0].ID
			}
			return s, nil
		}
	}

	// Migrate legacy scene.json if present, or initialize default "main" file
	now := time.Now().UnixMilli()
	initial := []byte("{}")
	legacyPath := filepath.Join(baseDir, "scene.json")
	if legacy, err := os.ReadFile(legacyPath); err == nil && len(legacy) > 0 {
		initial = legacy
	}

	mainFile := FileMeta{ID: "main", Name: "main", UpdatedAt: now}
	if err := atomicWrite(s.scenePath("main"), initial); err != nil {
		return nil, err
	}
	s.index = Index{
		ActiveID: "main",
		Files:    []FileMeta{mainFile},
	}
	if err := s.saveIndex(); err != nil {
		return nil, err
	}
	return s, nil
}

// List returns a snapshot of the index sorted by most recently updated.
func (s *Store) List() Index {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Index{
		ActiveID: s.index.ActiveID,
		Files:    append([]FileMeta(nil), s.index.Files...),
	}
	sort.Slice(out.Files, func(i, j int) bool {
		return out.Files[i].UpdatedAt > out.Files[j].UpdatedAt
	})
	return out
}

// Create creates a new empty project file, sets it active, and returns its metadata.
func (s *Store) Create(name string) (FileMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = fmt.Sprintf("untitled-%d", len(s.index.Files)+1)
	}
	id := s.uniqueID(slugify(cleanName))
	meta := FileMeta{
		ID:        id,
		Name:      cleanName,
		UpdatedAt: time.Now().UnixMilli(),
	}
	if err := atomicWrite(s.scenePath(id), []byte("{}")); err != nil {
		return FileMeta{}, err
	}
	s.index.Files = append([]FileMeta{meta}, s.index.Files...)
	s.index.ActiveID = id
	if err := s.saveIndex(); err != nil {
		return FileMeta{}, err
	}
	return meta, nil
}

// ReadScene returns the JSON bytes for file id and marks it as active.
func (s *Store) ReadScene(id string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !isValidID(id) || s.findIndex(id) < 0 {
		return nil, os.ErrNotExist
	}
	s.index.ActiveID = id
	_ = s.saveIndex()

	data, err := os.ReadFile(s.scenePath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// ReadActiveScene reads the currently active file's scene JSON.
func (s *Store) ReadActiveScene() ([]byte, error) {
	s.mu.Lock()
	activeID := s.index.ActiveID
	s.mu.Unlock()
	if activeID == "" {
		return nil, nil
	}
	return s.ReadScene(activeID)
}

// WriteScene atomically writes scene JSON for id and updates UpdatedAt & ActiveID.
func (s *Store) WriteScene(id string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.findIndex(id)
	if !isValidID(id) || idx < 0 {
		return os.ErrNotExist
	}
	if err := atomicWrite(s.scenePath(id), data); err != nil {
		return err
	}
	s.index.Files[idx].UpdatedAt = time.Now().UnixMilli()
	s.index.ActiveID = id
	return s.saveIndex()
}

// WriteActiveScene writes to the currently active file.
func (s *Store) WriteActiveScene(data []byte) error {
	s.mu.Lock()
	activeID := s.index.ActiveID
	s.mu.Unlock()
	if activeID == "" {
		return os.ErrNotExist
	}
	return s.WriteScene(activeID, data)
}

// Rename updates a file's display name.
func (s *Store) Rename(id, newName string) (FileMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.findIndex(id)
	if !isValidID(id) || idx < 0 {
		return FileMeta{}, os.ErrNotExist
	}
	clean := strings.TrimSpace(newName)
	if clean == "" {
		return FileMeta{}, errors.New("name cannot be empty")
	}
	s.index.Files[idx].Name = clean
	s.index.Files[idx].UpdatedAt = time.Now().UnixMilli()
	if err := s.saveIndex(); err != nil {
		return FileMeta{}, err
	}
	return s.index.Files[idx], nil
}

// Delete removes a file. If the last file is removed, a fresh "main" file is created.
func (s *Store) Delete(id string) (Index, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.findIndex(id)
	if !isValidID(id) || idx < 0 {
		return Index{}, os.ErrNotExist
	}
	_ = os.Remove(s.scenePath(id))
	s.index.Files = append(s.index.Files[:idx], s.index.Files[idx+1:]...)

	if len(s.index.Files) == 0 {
		now := time.Now().UnixMilli()
		_ = atomicWrite(s.scenePath("main"), []byte("{}"))
		s.index.Files = []FileMeta{{ID: "main", Name: "main", UpdatedAt: now}}
		s.index.ActiveID = "main"
	} else if s.index.ActiveID == id {
		s.index.ActiveID = s.index.Files[0].ID
	}

	if err := s.saveIndex(); err != nil {
		return Index{}, err
	}
	return Index{
		ActiveID: s.index.ActiveID,
		Files:    append([]FileMeta(nil), s.index.Files...),
	}, nil
}

// ServeAPI handles /api/files, /api/files/{id}, and /api/scene routes.
// Returns true if the request path matched an API endpoint.
func (s *Store) ServeAPI(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	if p == "/api/files" {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, s.List())
		case http.MethodPost:
			var req struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
			meta, err := s.Create(req.Name)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return true
			}
			writeJSON(w, http.StatusCreated, meta)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return true
	}

	if strings.HasPrefix(p, "/api/files/") {
		id := strings.TrimPrefix(p, "/api/files/")
		if !isValidID(id) {
			http.Error(w, "invalid file id", http.StatusBadRequest)
			return true
		}
		switch r.Method {
		case http.MethodGet:
			data, err := s.ReadScene(id)
			if errors.Is(err, os.ErrNotExist) {
				http.Error(w, "file not found", http.StatusNotFound)
				return true
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return true
			}
			if len(data) == 0 {
				w.WriteHeader(http.StatusNoContent)
				return true
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(data)
		case http.MethodPut, http.MethodPost:
			body, err := io.ReadAll(io.LimitReader(r.Body, maxSceneBytes))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return true
			}
			if err := s.WriteScene(id, body); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					http.Error(w, "file not found", http.StatusNotFound)
				} else {
					http.Error(w, err.Error(), http.StatusInternalServerError)
				}
				return true
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPatch:
			var req struct {
				Name string `json:"name"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return true
			}
			meta, err := s.Rename(id, req.Name)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					http.Error(w, "file not found", http.StatusNotFound)
				} else {
					http.Error(w, err.Error(), http.StatusBadRequest)
				}
				return true
			}
			writeJSON(w, http.StatusOK, meta)
		case http.MethodDelete:
			idx, err := s.Delete(id)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					http.Error(w, "file not found", http.StatusNotFound)
				} else {
					http.Error(w, err.Error(), http.StatusInternalServerError)
				}
				return true
			}
			writeJSON(w, http.StatusOK, idx)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return true
	}

	if p == "/api/scene" {
		switch r.Method {
		case http.MethodGet:
			data, err := s.ReadActiveScene()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return true
			}
			if len(data) == 0 {
				w.WriteHeader(http.StatusNoContent)
				return true
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(data)
		case http.MethodPut, http.MethodPost:
			body, err := io.ReadAll(io.LimitReader(r.Body, maxSceneBytes))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return true
			}
			if err := s.WriteActiveScene(body); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return true
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return true
	}

	return false
}

func (s *Store) findIndex(id string) int {
	for i, f := range s.index.Files {
		if f.ID == id {
			return i
		}
	}
	return -1
}

func (s *Store) uniqueID(base string) string {
	if s.findIndex(base) < 0 {
		return base
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if s.findIndex(cand) < 0 {
			return cand
		}
	}
}

func (s *Store) scenePath(id string) string {
	return filepath.Join(s.files, id+".json")
}

func (s *Store) saveIndex() error {
	b, err := json.MarshalIndent(s.index, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(s.idxPath, b)
}

func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return os.WriteFile(path, data, 0o644)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return os.WriteFile(path, data, 0o644)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func slugify(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "file"
	}
	return out
}

func isValidID(id string) bool {
	if id == "" || strings.Contains(id, "/") || strings.Contains(id, "\\") || strings.Contains(id, "..") {
		return false
	}
	return true
}
