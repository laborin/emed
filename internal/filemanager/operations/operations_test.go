package operations

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write failed: %v", err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	return string(data)
}

func assertExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected %s to exist: %v", path, err)
	}
}

func assertNotExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to not exist, stat error: %v", path, err)
	}
}

func TestCreateFile(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "existing.txt"), "keep")
	ops := New(root)

	tests := []struct {
		name    string
		file    string
		wantErr bool
	}{
		{name: "new file", file: "new.txt"},
		{name: "empty name", file: "", wantErr: true},
		{name: "slash", file: "sub/new.txt", wantErr: true},
		{name: "backslash", file: `sub\new.txt`, wantErr: true},
		{name: "already exists", file: "existing.txt", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ops.CreateFile(root, tc.file)
			if (err != nil) != tc.wantErr {
				t.Fatalf("CreateFile(%q) error = %v, wantErr %v", tc.file, err, tc.wantErr)
			}
		})
	}

	assertExists(t, filepath.Join(root, "new.txt"))
	if got := readFile(t, filepath.Join(root, "existing.txt")); got != "keep" {
		t.Fatalf("existing file was modified: %q", got)
	}
}

func TestCreateDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "existing"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	ops := New(root)

	tests := []struct {
		name    string
		dir     string
		wantErr bool
	}{
		{name: "new directory", dir: "new"},
		{name: "empty name", dir: "", wantErr: true},
		{name: "slash", dir: "a/b", wantErr: true},
		{name: "backslash", dir: `a\b`, wantErr: true},
		{name: "already exists", dir: "existing", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ops.CreateDirectory(root, tc.dir)
			if (err != nil) != tc.wantErr {
				t.Fatalf("CreateDirectory(%q) error = %v, wantErr %v", tc.dir, err, tc.wantErr)
			}
		})
	}

	info, err := os.Stat(filepath.Join(root, "new"))
	if err != nil || !info.IsDir() {
		t.Fatalf("expected new directory, stat error: %v", err)
	}
}

func TestDeletePath(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	outside := filepath.Join(parent, "outside.txt")
	file := filepath.Join(root, "file.txt")
	dir := filepath.Join(root, "dir")
	writeFile(t, outside, "outside")
	writeFile(t, file, "file")
	writeFile(t, filepath.Join(dir, "nested", "deep.txt"), "deep")
	ops := New(root)

	if err := ops.DeletePath(outside); err == nil {
		t.Fatal("expected error deleting a file outside the working directory")
	}
	assertExists(t, outside)

	if err := ops.DeletePath(root); err == nil {
		t.Fatal("expected error deleting the working directory")
	}
	assertExists(t, root)

	if err := ops.DeletePath(file); err != nil {
		t.Fatalf("delete file failed: %v", err)
	}
	assertNotExists(t, file)

	if err := ops.DeletePath(dir); err != nil {
		t.Fatalf("delete directory failed: %v", err)
	}
	assertNotExists(t, dir)
}

func TestRenamePath(t *testing.T) {
	root := t.TempDir()
	oldPath := filepath.Join(root, "old.txt")
	writeFile(t, oldPath, "content")
	writeFile(t, filepath.Join(root, "taken.txt"), "taken")
	ops := New(root)

	for _, name := range []string{"", "sub/new.txt", `sub\new.txt`, "taken.txt"} {
		if err := ops.RenamePath(oldPath, name); err == nil {
			t.Fatalf("RenamePath(%q) expected error", name)
		}
	}
	assertExists(t, oldPath)
	if got := readFile(t, filepath.Join(root, "taken.txt")); got != "taken" {
		t.Fatalf("destination was overwritten: %q", got)
	}

	if err := ops.RenamePath(oldPath, "new.txt"); err != nil {
		t.Fatalf("rename failed: %v", err)
	}
	assertNotExists(t, oldPath)
	if got := readFile(t, filepath.Join(root, "new.txt")); got != "content" {
		t.Fatalf("renamed file content = %q", got)
	}
}

func TestCopyPathFile(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "script.sh")
	dst := filepath.Join(root, "copy.sh")
	writeFile(t, src, "#!/bin/sh\n")
	if err := os.Chmod(src, 0o755); err != nil {
		t.Fatalf("chmod failed: %v", err)
	}

	if err := New(root).CopyPath(src, dst); err != nil {
		t.Fatalf("copy failed: %v", err)
	}

	if got := readFile(t, dst); got != "#!/bin/sh\n" {
		t.Fatalf("copied content = %q", got)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("copied mode = %v, want 0755", info.Mode().Perm())
	}
}

func TestCopyPathDirectory(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	dst := filepath.Join(root, "dst")
	writeFile(t, filepath.Join(src, "a.txt"), "a")
	writeFile(t, filepath.Join(src, "sub", "b.txt"), "b")

	if err := New(root).CopyPath(src, dst); err != nil {
		t.Fatalf("copy failed: %v", err)
	}

	if got := readFile(t, filepath.Join(dst, "a.txt")); got != "a" {
		t.Fatalf("a.txt content = %q", got)
	}
	if got := readFile(t, filepath.Join(dst, "sub", "b.txt")); got != "b" {
		t.Fatalf("sub/b.txt content = %q", got)
	}
	assertExists(t, filepath.Join(src, "a.txt"))
}

func TestCopyPathDirectoryKeepsSymlinks(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	dst := filepath.Join(root, "dst")
	writeFile(t, filepath.Join(src, "lib", "mod.txt"), "mod")
	writeFile(t, filepath.Join(src, "a.txt"), "a")

	links := map[string]string{
		"lib64":    "lib",
		"a-link":   "a.txt",
		"dangling": "missing.txt",
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(src, name)); err != nil {
			t.Fatalf("symlink failed: %v", err)
		}
	}

	if err := New(root).CopyPath(src, dst); err != nil {
		t.Fatalf("copy failed: %v", err)
	}

	for name, target := range links {
		got, err := os.Readlink(filepath.Join(dst, name))
		if err != nil {
			t.Fatalf("%s is not a symlink in the copy: %v", name, err)
		}
		if got != target {
			t.Fatalf("%s points to %q, want %q", name, got, target)
		}
	}
	if got := readFile(t, filepath.Join(dst, "lib64", "mod.txt")); got != "mod" {
		t.Fatalf("lib64/mod.txt content = %q", got)
	}
}

func TestCopyPathReadOnlyDirectory(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	dst := filepath.Join(root, "dst")
	writeFile(t, filepath.Join(src, "a.txt"), "a")
	writeFile(t, filepath.Join(src, "sub", "b.txt"), "b")

	for _, dir := range []string{filepath.Join(src, "sub"), src} {
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatalf("chmod failed: %v", err)
		}
	}
	t.Cleanup(func() {
		for _, dir := range []string{src, filepath.Join(src, "sub"), dst, filepath.Join(dst, "sub")} {
			_ = os.Chmod(dir, 0o755)
		}
	})

	if err := New(root).CopyPath(src, dst); err != nil {
		t.Fatalf("copy failed: %v", err)
	}

	if got := readFile(t, filepath.Join(dst, "a.txt")); got != "a" {
		t.Fatalf("a.txt content = %q", got)
	}
	if got := readFile(t, filepath.Join(dst, "sub", "b.txt")); got != "b" {
		t.Fatalf("sub/b.txt content = %q", got)
	}
	for _, dir := range []string{dst, filepath.Join(dst, "sub")} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat failed: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o555 {
			t.Fatalf("%s mode = %o, want 555", dir, got)
		}
	}
}

func TestCopyPathSymlinkCopiesTheLink(t *testing.T) {
	// "." is the important case: following a link to its own parent directory
	// makes the copy recurse into itself.
	for _, target := range []string{".", "a.txt", "missing.txt"} {
		t.Run(target, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "a.txt"), "a")
			src := filepath.Join(root, "link")
			dst := filepath.Join(root, "link_1")
			if err := os.Symlink(target, src); err != nil {
				t.Fatalf("symlink failed: %v", err)
			}

			if err := New(root).CopyPath(src, dst); err != nil {
				t.Fatalf("copy failed: %v", err)
			}

			got, err := os.Readlink(dst)
			if err != nil {
				t.Fatalf("the copy is not a symlink: %v", err)
			}
			if got != target {
				t.Fatalf("copy points to %q, want %q", got, target)
			}
		})
	}
}

func TestCopyPathIntoItself(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "dir")
	writeFile(t, filepath.Join(src, "a.txt"), "a")
	writeFile(t, filepath.Join(src, "sub", "b.txt"), "b")
	ops := New(root)

	tests := []struct {
		name string
		dst  string
	}{
		{name: "same path", dst: src},
		{name: "direct child", dst: filepath.Join(src, "dir")},
		{name: "nested child", dst: filepath.Join(src, "sub", "dir")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := ops.CopyPath(src, tc.dst); err == nil {
				t.Fatalf("CopyPath(%s, %s) expected error", src, tc.dst)
			}
		})
	}

	assertNotExists(t, filepath.Join(src, "dir"))
	assertNotExists(t, filepath.Join(src, "sub", "dir"))
}

func TestCopyPathFileOntoItselfKeepsContent(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "file.txt")
	writeFile(t, src, "content")

	if err := New(root).CopyPath(src, src); err == nil {
		t.Fatal("expected error copying a file onto itself")
	}
	if got := readFile(t, src); got != "content" {
		t.Fatalf("file content = %q, want %q", got, "content")
	}
}

func TestCopyPathSiblingWithSamePrefix(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "dir")
	dst := filepath.Join(root, "dir_1")
	writeFile(t, filepath.Join(src, "a.txt"), "a")

	if err := New(root).CopyPath(src, dst); err != nil {
		t.Fatalf("copy failed: %v", err)
	}
	if got := readFile(t, filepath.Join(dst, "a.txt")); got != "a" {
		t.Fatalf("a.txt content = %q", got)
	}
}

func TestMovePath(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	outside := filepath.Join(parent, "outside.txt")
	src := filepath.Join(root, "file.txt")
	writeFile(t, outside, "outside")
	writeFile(t, src, "content")
	if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	ops := New(root)

	if err := ops.MovePath(outside, filepath.Join(root, "outside.txt")); err == nil {
		t.Fatal("expected error moving a file from outside the working directory")
	}
	assertExists(t, outside)

	if err := ops.MovePath(src, filepath.Join(parent, "moved.txt")); err == nil {
		t.Fatal("expected error moving a file outside the working directory")
	}
	assertExists(t, src)

	dst := filepath.Join(root, "dir", "file.txt")
	if err := ops.MovePath(src, dst); err != nil {
		t.Fatalf("move failed: %v", err)
	}
	assertNotExists(t, src)
	if got := readFile(t, dst); got != "content" {
		t.Fatalf("moved file content = %q", got)
	}
}

func TestValidatePath(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	ops := New(root)

	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{name: "working directory", path: root},
		{name: "child", path: filepath.Join(root, "a", "b.txt")},
		{name: "parent", path: parent, wantErr: true},
		{name: "sibling with same prefix", path: root + "-other", wantErr: true},
		{name: "escape with dot dot", path: filepath.Join(root, "..", "x"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ops.ValidatePath(tc.path)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidatePath(%q) error = %v, wantErr %v", tc.path, err, tc.wantErr)
			}
		})
	}
}
