package logviewer

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FileInfo describes a discovered runtime log file.
type FileInfo struct {
	Name      string `json:"name"`
	Source    string `json:"source"`
	SizeBytes int64  `json:"size_bytes"`
	ModTime   string `json:"mod_time"`
}

// TailResult returns filtered trailing lines from a runtime log file.
type TailResult struct {
	File  string   `json:"file"`
	Lines []string `json:"lines"`
}

// ListFiles discovers *.log files inside Website/.runtime and Owner/.runtime.
func ListFiles(dirs ...string) []FileInfo {
	files := make([]FileInfo, 0)
	seen := make(map[string]bool)

	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".log") {
				continue
			}
			full := filepath.Join(dir, e.Name())
			abs, err := filepath.Abs(full)
			if err != nil || seen[abs] {
				continue
			}
			seen[abs] = true
			info, err := e.Info()
			if err != nil {
				continue
			}
			files = append(files, FileInfo{
				Name:      e.Name(),
				Source:    filepath.Base(filepath.Dir(dir)),
				SizeBytes: info.Size(),
				ModTime:   info.ModTime().UTC().Format("2006-01-02T15:04:05Z"),
			})
		}
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].ModTime > files[j].ModTime
	})
	return files
}

// ReadTail safely reads the last maxLines of the named log file from the allowed dirs.
func ReadTail(name, search string, maxLines int, dirs ...string) (TailResult, error) {
	if maxLines <= 0 || maxLines > 500 {
		maxLines = 150
	}
	safeName := filepath.Base(strings.TrimSpace(name))
	if safeName == "" || safeName == "." || !strings.HasSuffix(strings.ToLower(safeName), ".log") {
		return TailResult{File: safeName, Lines: []string{}}, os.ErrNotExist
	}

	var found string
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, safeName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			found = candidate
			break
		}
	}
	if found == "" {
		return TailResult{File: safeName, Lines: []string{}}, os.ErrNotExist
	}

	data, err := os.ReadFile(found)
	if err != nil {
		return TailResult{File: safeName, Lines: []string{}}, err
	}

	rawLines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	q := strings.ToLower(strings.TrimSpace(search))
	filtered := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if line == "" {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(line), q) {
			continue
		}
		filtered = append(filtered, line)
	}
	if len(filtered) > maxLines {
		filtered = filtered[len(filtered)-maxLines:]
	}
	return TailResult{File: safeName, Lines: filtered}, nil
}
