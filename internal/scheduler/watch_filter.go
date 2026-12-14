package scheduler

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/2panel-dev/2panel/internal/model"
)

// addWatchPath registers a file, or recursively registers every directory
// below it when watch.Recursive is enabled.
func addWatchPath(watcher fsnotifyAdapter, recursive bool, root string) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || !recursive {
		return watcher.Add(root)
	}
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			return watcher.Add(path)
		}
		return nil
	})
}

// fsnotifyAdapter is a tiny interface so tests can assert the registration
// walk without creating real inotify descriptors.
type fsnotifyAdapter interface {
	Add(name string) error
}

func splitPatternLines(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), "\r"))
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func matchPathPatterns(patterns []string, path string) bool {
	if len(patterns) == 0 {
		return true
	}
	clean := filepath.ToSlash(path)
	for _, pattern := range patterns {
		if matchDoubleStar(filepath.ToSlash(pattern), clean) {
			return true
		}
	}
	return false
}

func matchDoubleStar(pattern, value string) bool {
	if !strings.Contains(pattern, "**") {
		ok, err := filepath.Match(pattern, value)
		if err == nil && ok {
			return true
		}
		// Also allow a bare basename pattern.
		ok, err = filepath.Match(pattern, filepath.Base(value))
		return err == nil && ok
	}
	var re strings.Builder
	re.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		switch {
		case ch == '*' && i+1 < len(pattern) && pattern[i+1] == '*':
			re.WriteString(".*")
			i++
			if i+1 < len(pattern) && pattern[i+1] == '/' {
				i++
			}
		case ch == '*':
			re.WriteString("[^/]*")
		case ch == '?':
			re.WriteString("[^/]")
		default:
			re.WriteString(regexp.QuoteMeta(string(ch)))
		}
	}
	re.WriteString("$")
	reExpr, err := regexp.Compile(re.String())
	if err != nil {
		return false
	}
	return reExpr.MatchString(value)
}

func pathAllowed(watch *model.FileWatch, path string) bool {
	base := filepath.Base(path)
	if watch.IgnoreHidden && strings.HasPrefix(base, ".") {
		return false
	}
	include := splitPatternLines(watch.IncludePatterns)
	if len(include) > 0 && !matchPathPatterns(include, path) {
		return false
	}
	exclude := splitPatternLines(watch.ExcludePatterns)
	if len(exclude) > 0 && matchPathPatterns(exclude, path) {
		return false
	}
	if watch.MaxFileSize > 0 || watch.MinFileSize > 0 {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			if watch.MinFileSize > 0 && info.Size() < watch.MinFileSize {
				return false
			}
			if watch.MaxFileSize > 0 && info.Size() > watch.MaxFileSize {
				return false
			}
		}
	}
	return true
}

// WaitForStableFile is exported for the file-watch service, which waits before
// recording and executing a task so partial writes are not processed.
func WaitForStableFile(path string, seconds uint) {
	if seconds == 0 {
		return
	}
	window := time.Duration(seconds) * time.Second
	deadline := time.Now().Add(window * 2)
	var lastSize, lastMod int64
	lastChange := time.Now()
	for time.Now().Before(deadline) {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return
		}
		if info.Size() == lastSize && info.ModTime().UnixNano() == lastMod {
			if time.Since(lastChange) >= window {
				return
			}
		} else {
			lastSize = info.Size()
			lastMod = info.ModTime().UnixNano()
			lastChange = time.Now()
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// sizePathAllowed applies the hidden/include/exclude filters to a file when
// summing directory sizes. The per-file Min/Max size bounds are intentionally
// NOT applied here: they filter single-file trigger events, while a directory
// size must count every matching file to be meaningful.
func sizePathAllowed(watch *model.FileWatch, path string) bool {
	base := filepath.Base(path)
	if watch.IgnoreHidden && strings.HasPrefix(base, ".") {
		return false
	}
	include := splitPatternLines(watch.IncludePatterns)
	if len(include) > 0 && !matchPathPatterns(include, path) {
		return false
	}
	exclude := splitPatternLines(watch.ExcludePatterns)
	if len(exclude) > 0 && matchPathPatterns(exclude, path) {
		return false
	}
	return true
}

// dirSize returns the total size in bytes of the files under root that pass
// the watch's hidden/include/exclude filters. A file root reports its own
// size when it passes the filters. Missing paths count as zero.
func dirSize(watch *model.FileWatch, root string) int64 {
	info, err := os.Stat(root)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		if sizePathAllowed(watch, root) {
			return info.Size()
		}
		return 0
	}
	var total int64
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path != root {
				if watch.IgnoreHidden && strings.HasPrefix(entry.Name(), ".") {
					return filepath.SkipDir
				}
				if !watch.Recursive {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !sizePathAllowed(watch, path) {
			return nil
		}
		if fi, err := entry.Info(); err == nil {
			total += fi.Size()
		}
		return nil
	})
	return total
}
