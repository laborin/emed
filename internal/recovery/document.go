// Package recovery keeps copies of unsaved documents outside the project, so
// they survive a crash, a power cut or a dropped connection.
//
// Every running emed owns one directory with a lock file. The system releases
// the lock when the process dies, no matter how, so a directory that can be
// locked belongs to an emed that is gone.
package recovery

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const formatVersion = 1

// Document is the copy of one unsaved document.
type Document struct {
	// Project is the project root, empty in single file mode.
	Project string `json:"project,omitempty"`
	// Path is the absolute path of the file, empty for an untitled document.
	Path    string `json:"path,omitempty"`
	Content string `json:"content"`
	Row     int    `json:"row"`
	Col     int    `json:"col"`
	// BaseModTime is the modification time of the file the edits started from.
	BaseModTime time.Time `json:"baseModTime"`
	SavedAt     time.Time `json:"savedAt"`
}

type documentFile struct {
	Version int `json:"version"`
	Document
}

// DefaultDir returns the directory where the copies are stored.
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".emed", "swap"), nil
}

// IsSaved reports if the file on disk already has the content of the copy.
func (d Document) IsSaved() bool {
	if d.Path == "" {
		return false
	}
	data, err := os.ReadFile(d.Path)
	return err == nil && string(data) == d.Content
}

func readDocument(path string) (Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Document{}, err
	}
	var file documentFile
	if err := json.Unmarshal(data, &file); err != nil {
		return Document{}, err
	}
	if file.Version != formatVersion {
		return Document{}, fmt.Errorf("unknown format version %d", file.Version)
	}
	return file.Document, nil
}

// writeDocument replaces path in one step, so a crash in the middle leaves
// the previous copy intact.
func writeDocument(path string, doc Document) error {
	data, err := json.Marshal(documentFile{Version: formatVersion, Document: doc})
	if err != nil {
		return err
	}

	tmp := path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp) // the write error is the one that matters
	}
	return err
}
