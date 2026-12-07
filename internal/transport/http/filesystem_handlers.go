package httptransport

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	"voice-agent-system/internal/app"
)

type directoryBrowserItem struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	IsDir bool   `json:"is_dir"`
}

type directoryBrowserRoot struct {
	Path string
	Name string
}

// listDirectories exposes a deliberately limited directory browser. The UI
// selects paths on the API host, which keeps browser and desktop behavior
// identical while avoiding arbitrary filesystem access.
func listDirectories(_ *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		roots := directoryBrowserRoots()
		requested := strings.TrimSpace(c.Query("path"))
		if requested == "" {
			requested = directoryBrowserRootPath()
		}

		directory, err := allowedDirectoryPath(requested, roots)
		if err != nil {
			c.String(http.StatusBadRequest, "directory is not available")
			return
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		items := make([]directoryBrowserItem, 0, len(entries))
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			items = append(items, directoryBrowserItem{
				Path:  filepath.ToSlash(filepath.Join(directory, entry.Name())),
				Name:  entry.Name(),
				IsDir: true,
			})
		}
		sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })

		parent := filepath.Dir(directory)
		if _, err := allowedDirectoryPath(parent, roots); err != nil || parent == directory {
			parent = ""
		}
		c.JSON(http.StatusOK, gin.H{
			"current": filepath.ToSlash(directory),
			"parent":  filepath.ToSlash(parent),
			"items":   items,
		})
	}
}

func directoryBrowserRoots() []directoryBrowserRoot {
	seen := map[string]bool{}
	roots := make([]directoryBrowserRoot, 0, 3)
	add := func(path, name string) {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return
		}
		absolute = filepath.Clean(absolute)
		if seen[absolute] {
			return
		}
		info, err := os.Stat(absolute)
		if err != nil || !info.IsDir() {
			return
		}
		seen[absolute] = true
		roots = append(roots, directoryBrowserRoot{Path: absolute, Name: name})
	}
	add(directoryBrowserRootPath(), "Root")
	return roots
}

func directoryBrowserRootPath() string {
	if volume := filepath.VolumeName(os.Getenv("SystemDrive")); volume != "" {
		return filepath.Clean(volume + string(filepath.Separator))
	}
	return string(filepath.Separator)
}

func allowedDirectoryPath(requested string, roots []directoryBrowserRoot) (string, error) {
	absolute, err := filepath.Abs(filepath.Clean(requested))
	if err != nil {
		return "", err
	}
	absolute = filepath.Clean(absolute)
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		return "", os.ErrNotExist
	}
	for _, root := range roots {
		relative, relErr := filepath.Rel(root.Path, absolute)
		if relErr == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return absolute, nil
		}
	}
	return "", os.ErrPermission
}
