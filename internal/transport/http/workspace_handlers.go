package httptransport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/attachments"
	"voice-agent-system/internal/auth"
)

type workspaceFileResponse struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	IsDir bool   `json:"is_dir"`
	Size  int64  `json:"size"`
}

type workspaceDiffResponse struct {
	Status    string `json:"status"`
	Diff      string `json:"diff"`
	Branch    string `json:"branch"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Files     int    `json:"files"`
}

const maxWorkspacePreviewBytes int64 = 700 * 1024
const maxConversationAttachmentBytes int64 = 10 * 1024 * 1024
const maxConversationUploadBytes int64 = 100 * 1024 * 1024

type conversationAttachmentResponse struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"`
}

type workspaceFileContentResponse struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Content string `json:"content"`
}

type workspaceAuditFinding struct {
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Line     string `json:"line,omitempty"`
	Message  string `json:"message"`
}

func listConversationFiles(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		root, ok := conversationWorkspaceRoot(c, a)
		if !ok {
			return
		}
		relative := filepath.Clean(strings.TrimSpace(c.Query("path")))
		if relative == "." {
			relative = ""
		}
		directory, err := safeWorkspacePath(root, relative)
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		if attachments.IsManaged(directory) {
			c.String(http.StatusForbidden, "attachments are not part of the workspace file tree")
			return
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		items := make([]workspaceFileResponse, 0, len(entries))
		for _, entry := range entries {
			info, infoErr := entry.Info()
			if infoErr != nil {
				continue
			}
			path := entry.Name()
			if relative != "" {
				path = filepath.Join(relative, entry.Name())
			}
			items = append(items, workspaceFileResponse{Path: filepath.ToSlash(path), Name: entry.Name(), IsDir: entry.IsDir(), Size: info.Size()})
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].IsDir != items[j].IsDir {
				return items[i].IsDir
			}
			return items[i].Name < items[j].Name
		})
		c.JSON(http.StatusOK, gin.H{"root": root, "items": items})
	}
}

func readConversationFile(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		relative := filepath.Clean(strings.TrimSpace(c.Query("path")))
		if relative == "." || relative == "" {
			c.String(http.StatusBadRequest, "file path is required")
			return
		}
		ownerID := auth.FromContext(c.Request.Context()).UserID
		path, managed, err := attachments.ResolveRead(ownerID, relative)
		if managed {
			if _, accessErr := a.Conversations.GetConversation(c.Request.Context(), ownerID, c.Param("id")); accessErr != nil {
				writeConversationError(c, accessErr)
				return
			}
		} else {
			root, ok := conversationWorkspaceRoot(c, a)
			if !ok {
				return
			}
			path, err = safeWorkspacePath(root, relative)
			if err == nil {
				if _, managed, attachmentErr := attachments.ResolveRead(ownerID, path); managed {
					err = attachmentErr
				}
			}
		}
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		info, err := os.Stat(path)
		if err != nil {
			c.String(http.StatusNotFound, err.Error())
			return
		}
		if !info.Mode().IsRegular() {
			c.String(http.StatusBadRequest, "only regular files can be previewed")
			return
		}
		if info.Size() > maxWorkspacePreviewBytes {
			c.String(http.StatusRequestEntityTooLarge, "file is larger than 700 KB and cannot be previewed")
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		if !utf8.Valid(data) {
			c.String(http.StatusUnsupportedMediaType, "binary files cannot be previewed")
			return
		}
		c.JSON(http.StatusOK, workspaceFileContentResponse{Path: filepath.ToSlash(relative), Size: int64(len(data)), Content: string(data)})
	}
}

func uploadConversationAttachments(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		ownerID := auth.FromContext(c.Request.Context()).UserID
		conv, err := a.Conversations.GetConversation(c.Request.Context(), ownerID, c.Param("id"))
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxConversationUploadBytes)
		reader, err := c.Request.MultipartReader()
		if err != nil {
			c.String(http.StatusBadRequest, "invalid attachment upload: %v", err)
			return
		}
		var directory string
		saved := false
		defer func() {
			if !saved && directory != "" {
				_ = os.RemoveAll(directory)
			}
		}()
		var items []conversationAttachmentResponse
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				status, err := attachmentUploadError(err)
				c.String(status, err.Error())
				return
			}
			if part.FormName() != "files" || part.FileName() == "" {
				continue
			}
			name := strings.TrimSpace(part.FileName())
			if name == "." || name == ".." || name == "" || strings.ContainsAny(name, `/\\<>:"|?*`) || strings.ContainsFunc(name, unicode.IsControl) {
				c.String(http.StatusBadRequest, "invalid attachment filename")
				return
			}
			if directory == "" {
				directory, err = attachments.NewBatch(ownerID, conv.ID)
				if err != nil {
					c.String(http.StatusInternalServerError, "cannot create attachment directory")
					return
				}
			}
			path := filepath.Join(directory, fmt.Sprintf("%d-%s", len(items), name))
			size, status, err := saveAttachmentPart(path, part)
			if err != nil {
				c.String(status, err.Error())
				return
			}
			mimeType := part.Header.Get("Content-Type")
			if mimeType == "" {
				mimeType = "application/octet-stream"
			}
			items = append(items, conversationAttachmentResponse{Name: name, Path: filepath.ToSlash(path), MimeType: mimeType, Size: size})
		}
		if len(items) == 0 {
			c.String(http.StatusBadRequest, "at least one attachment is required")
			return
		}
		saved = true
		c.JSON(http.StatusCreated, gin.H{"items": items})
	}
}

func saveAttachmentPart(path string, part *multipart.Part) (int64, int, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, http.StatusInternalServerError, errors.New("cannot create attachment")
	}
	size, copyErr := io.Copy(file, io.LimitReader(part, maxConversationAttachmentBytes+1))
	closeErr := file.Close()
	var tooLarge *http.MaxBytesError
	if errors.As(copyErr, &tooLarge) {
		return 0, http.StatusRequestEntityTooLarge, errors.New("attachment upload exceeds 100 MiB")
	}
	if copyErr != nil || closeErr != nil {
		return 0, http.StatusInternalServerError, errors.New("cannot save attachment")
	}
	if size > maxConversationAttachmentBytes {
		return 0, http.StatusRequestEntityTooLarge, errors.New("attachment exceeds 10 MB")
	}
	return size, http.StatusCreated, nil
}

func attachmentUploadError(err error) (int, error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return http.StatusRequestEntityTooLarge, errors.New("attachment upload exceeds 100 MiB")
	}
	return http.StatusBadRequest, fmt.Errorf("invalid attachment upload: %w", err)
}

func getConversationDiff(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		root, ok := conversationWorkspaceRoot(c, a)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		status := runGit(ctx, root, "status", "--short")
		diff := gitWorkingTreeDiff(ctx, root)
		branch := strings.TrimSpace(runGit(ctx, root, "branch", "--show-current"))
		additions, deletions := gitDiffLineStats(ctx, root)
		files := countStatusLines(status)
		c.JSON(http.StatusOK, workspaceDiffResponse{
			Status:    status,
			Diff:      diff,
			Branch:    branch,
			Additions: additions,
			Deletions: deletions,
			Files:     files,
		})
	}
}

func auditConversationWorkspace(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		root, ok := conversationWorkspaceRoot(c, a)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		output := runGit(ctx, root, "diff", "--check")
		findings := make([]workspaceAuditFinding, 0)
		for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			path, location, message := line, "", "Whitespace or formatting issue"
			if index := strings.Index(line, ": "); index >= 0 {
				path, message = line[:index], line[index+2:]
			}
			if index := strings.LastIndex(path, ":"); index >= 0 {
				location = path[index+1:]
				path = path[:index]
			}
			findings = append(findings, workspaceAuditFinding{Severity: "warning", Path: path, Line: location, Message: message})
		}
		c.JSON(http.StatusOK, gin.H{"items": findings, "checked": true})
	}
}

func conversationWorkspaceRoot(c *gin.Context, a *app.App) (string, bool) {
	authCtx := auth.FromContext(c.Request.Context())
	conv, err := a.Conversations.GetConversation(c.Request.Context(), authCtx.UserID, c.Param("id"))
	if err != nil {
		writeConversationError(c, err)
		return "", false
	}
	root := strings.TrimSpace(conv.PrimaryWorkingDir)
	if root == "" {
		c.String(http.StatusBadRequest, "conversation has no primary working directory")
		return "", false
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		c.String(http.StatusBadRequest, "conversation workspace is unavailable")
		return "", false
	}
	return root, true
}

// workspaceBranch reports the current git branch of a directory so the new-
// conversation composer can show it next to the directory picker. The mode
// (direct vs worktree) is chosen separately; the branch is informational for
// worktrees created from HEAD.
func workspaceBranch(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		target := strings.TrimSpace(c.Query("path"))
		if target == "" {
			c.String(http.StatusBadRequest, "path is required")
			return
		}
		info, err := os.Stat(target)
		if err != nil || !info.IsDir() {
			c.String(http.StatusBadRequest, "path is not a directory")
			return
		}
		branch := strings.TrimSpace(runGit(c.Request.Context(), target, "branch", "--show-current"))
		if branch == "" {
			// Detached HEAD reports nothing; fall back to the short SHA.
			branch = strings.TrimSpace(runGit(c.Request.Context(), target, "rev-parse", "--short", "HEAD"))
		}
		isRepo := true
		if branch == "" || strings.HasPrefix(branch, "fatal:") || strings.HasPrefix(branch, "not a git repo") {
			isRepo = false
			branch = ""
		}
		c.JSON(http.StatusOK, gin.H{"branch": branch, "is_repo": isRepo})
	}
}

func safeWorkspacePath(root, name string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	if !workspaceContains(root, path) && !workspaceContains(resolvedRoot, path) {
		return "", os.ErrPermission
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if !workspaceContains(resolvedRoot, path) {
		return "", os.ErrPermission
	}
	return path, nil
}

func workspaceContains(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func runGit(ctx context.Context, root string, args ...string) string {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	output, err := command.CombinedOutput()
	if err != nil && len(output) == 0 {
		return err.Error()
	}
	return string(output)
}

func gitDiffLineStats(ctx context.Context, root string) (int, int) {
	output := runGit(ctx, root, "diff", "HEAD", "--no-ext-diff", "--numstat")
	if strings.HasPrefix(output, "fatal:") {
		output = runGit(ctx, root, "diff", "--no-ext-diff", "--numstat")
	}
	additions, deletions := 0, 0
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		additions += parseGitStatNumber(fields[0])
		deletions += parseGitStatNumber(fields[1])
	}
	return additions, deletions
}

func gitWorkingTreeDiff(ctx context.Context, root string) string {
	output := runGit(ctx, root, "diff", "HEAD", "--no-ext-diff", "--no-color")
	if strings.HasPrefix(output, "fatal:") {
		output = runGit(ctx, root, "diff", "--no-ext-diff", "--no-color")
	}
	paths := runGit(ctx, root, "ls-files", "--others", "--exclude-standard", "-z")
	for _, rawPath := range strings.Split(paths, "\x00") {
		path := filepath.ToSlash(strings.TrimSpace(rawPath))
		if path == "" {
			continue
		}
		absolute := filepath.Join(root, filepath.FromSlash(path))
		info, err := os.Stat(absolute)
		if err != nil || info.IsDir() || info.Size() > maxWorkspacePreviewBytes {
			continue
		}
		content, err := os.ReadFile(absolute)
		if err != nil {
			continue
		}
		if !utf8.Valid(content) {
			output += fmt.Sprintf("diff --git a/%s b/%s\nBinary files /dev/null and b/%s differ\n", path, path, path)
			continue
		}
		command := exec.CommandContext(ctx, "git", "-C", root, "diff", "--no-index", "--no-color", "--unified=3", "--", "/dev/null", absolute)
		diff, _ := command.CombinedOutput()
		text := string(diff)
		text = strings.ReplaceAll(text, "a/"+strings.TrimPrefix(filepath.ToSlash(absolute), "/"), "a/"+path)
		text = strings.ReplaceAll(text, "b/"+strings.TrimPrefix(filepath.ToSlash(absolute), "/"), "b/"+path)
		output += text
	}
	return output
}

func parseGitStatNumber(value string) int {
	if value == "-" {
		return 0
	}
	number := 0
	for _, char := range value {
		if char < '0' || char > '9' {
			return 0
		}
		number = number*10 + int(char-'0')
	}
	return number
}

func countStatusLines(status string) int {
	count := 0
	for _, line := range strings.Split(strings.TrimSpace(status), "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}
