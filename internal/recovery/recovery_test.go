package recovery

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func everything(Document) bool { return true }

func find(t *testing.T, root string) *Orphans {
	t.Helper()
	orphans, err := FindOrphans(root, everything)
	if err != nil {
		t.Fatalf("find orphans: %v", err)
	}
	t.Cleanup(func() { _ = orphans.Release() })
	return orphans
}

// crashed leaves docs on disk like an emed that died.
func crashed(t *testing.T, root string, docs ...Document) {
	t.Helper()
	store := NewStore(root)
	for i, doc := range docs {
		store.Put(i, doc)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func dirCount(t *testing.T, root string) int {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return len(entries)
}

func TestCopiesSurviveClose(t *testing.T) {
	root := filepath.Join(t.TempDir(), "swap")
	want := Document{
		Project:     "/project",
		Path:        "/project/a.txt",
		Content:     "uno\r\ndos ñ 🚀\r\n",
		Row:         1,
		Col:         3,
		BaseModTime: time.Now().Add(-time.Hour),
		SavedAt:     time.Now(),
	}
	crashed(t, root, want)

	orphans := find(t, root)
	if len(orphans.Items) != 1 {
		t.Fatalf("orphans = %d, want 1", len(orphans.Items))
	}
	got := orphans.Items[0].Document
	if !got.BaseModTime.Equal(want.BaseModTime) || !got.SavedAt.Equal(want.SavedAt) {
		t.Errorf("times changed: got %+v, want %+v", got, want)
	}
	got.BaseModTime, got.SavedAt = want.BaseModTime, want.SavedAt
	if got != want {
		t.Errorf("document = %+v, want %+v", got, want)
	}

	if err := orphans.Delete(orphans.Items[0]); err != nil {
		t.Fatal(err)
	}
	if err := orphans.Release(); err != nil {
		t.Fatal(err)
	}
	if n := dirCount(t, root); n != 0 {
		t.Errorf("%d directories left after deleting the last copy", n)
	}
}

func TestCopiesArePrivate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "swap")
	crashed(t, root, Document{Content: "secret"})

	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is readable by others: %v", path, info.Mode())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRunningInstanceIsNotOffered(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	store.Put(1, Document{Content: "still editing"})
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}

	if got := find(t, root).Items; len(got) != 0 {
		t.Fatalf("offered %d copies of a running emed", len(got))
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	first := find(t, root)
	if len(first.Items) != 1 {
		t.Fatalf("orphans after close = %d, want 1", len(first.Items))
	}
	if second := find(t, root); len(second.Items) != 0 {
		t.Error("two instances claimed the same copy")
	}
}

func TestRemoveAndDiscardLeaveNothing(t *testing.T) {
	root := t.TempDir()

	store := NewStore(root)
	store.Put(1, Document{Content: "a"})
	store.Remove(1)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store = NewStore(root)
	store.Put(1, Document{Content: "a"})
	store.Put(2, Document{Content: "b"})
	if err := store.Discard(); err != nil {
		t.Fatal(err)
	}
	store.Put(3, Document{Content: "late"})

	if n := dirCount(t, root); n != 0 {
		t.Errorf("%d directories left", n)
	}
}

func TestLastPutWins(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	for _, content := range []string{"1", "12", "123", "1234"} {
		store.Put(7, Document{Content: content})
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	items := find(t, root).Items
	if len(items) != 1 || items[0].Content != "1234" {
		t.Errorf("items = %+v, want only the last content", items)
	}
}

func TestOnlyNewestCopyOfAFile(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	crashed(t, root, Document{Path: "/a", Content: "new", SavedAt: now})
	crashed(t, root, Document{Path: "/a", Content: "old", SavedAt: now.Add(-time.Hour)})
	crashed(t, root, Document{Content: "untitled 1", SavedAt: now}, Document{Content: "untitled 2", SavedAt: now})

	orphans := find(t, root)
	if len(orphans.Items) != 3 {
		t.Fatalf("orphans = %+v, want 3", orphans.Items)
	}
	for _, item := range orphans.Items {
		if item.Content == "old" {
			t.Error("the older copy was offered")
		}
		if err := orphans.Delete(item); err != nil {
			t.Fatal(err)
		}
	}
	if err := orphans.Release(); err != nil {
		t.Fatal(err)
	}

	if items := find(t, root).Items; len(items) != 1 || items[0].Content != "old" {
		t.Errorf("the older copy was lost, got %+v", items)
	}
}

func TestDamagedAndForeignCopiesAreKept(t *testing.T) {
	root := t.TempDir()
	crashed(t, root, Document{Project: "/other", Content: "x"})
	copies, _ := filepath.Glob(filepath.Join(root, "*", "*"+documentExt))
	damaged := filepath.Join(filepath.Dir(copies[0]), "9"+documentExt)
	if err := os.WriteFile(damaged, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}

	orphans, err := FindOrphans(root, func(d Document) bool { return d.Project == "/mine" })
	if err != nil {
		t.Fatal(err)
	}
	if len(orphans.Items) != 0 {
		t.Errorf("offered %+v", orphans.Items)
	}
	for _, path := range []string{copies[0], damaged} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("copy removed: %v", err)
		}
	}
}

func TestWriteErrorIsReported(t *testing.T) {
	root := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(root)
	store.Put(1, Document{Content: "a"})
	if err := store.Flush(); err == nil {
		t.Error("Flush returned no error, but nothing was written")
	}
	if err := store.Close(); err == nil {
		t.Error("Close returned no error, but nothing was written")
	}
}

func TestIsSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("same\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !(Document{Path: path, Content: "same\n"}).IsSaved() {
		t.Error("a copy equal to the file must count as saved")
	}
	for _, doc := range []Document{{Path: path, Content: "other"}, {Path: path + "x"}, {Content: "same\n"}} {
		if doc.IsSaved() {
			t.Errorf("%+v must not count as saved", doc)
		}
	}
}

// Starting instances look for orphans while others create their directory.
func TestStartupRace(t *testing.T) {
	root := t.TempDir()
	stop := make(chan struct{})
	var scanner, writers sync.WaitGroup
	scanner.Add(1)
	go func() {
		defer scanner.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			orphans, err := FindOrphans(root, func(Document) bool { return false })
			if err != nil {
				t.Error(err)
				return
			}
			_ = orphans.Release()
		}
	}()

	for i := 0; i < 20; i++ {
		writers.Add(1)
		go func() {
			defer writers.Done()
			store := NewStore(root)
			store.Put(1, Document{Content: "x"})
			if err := store.Close(); err != nil {
				t.Errorf("close: %v", err)
			}
		}()
	}
	writers.Wait()
	close(stop)
	scanner.Wait()

	if items := find(t, root).Items; len(items) != 20 {
		t.Errorf("found %d copies, want 20", len(items))
	}
}
