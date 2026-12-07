package knowledgebase

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const maxEditableFileSize = 4 * 1024 * 1024

// Service 提供知识库注册和受控文件操作。
type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Create(ctx context.Context, ownerID, name, rootPath string) (KnowledgeBase, error) {
	if s == nil || s.repo == nil {
		return KnowledgeBase{}, errors.New("knowledge base service is unavailable")
	}
	name = strings.TrimSpace(name)
	rootPath = strings.TrimSpace(rootPath)
	if ownerID == "" || name == "" || rootPath == "" {
		return KnowledgeBase{}, ErrInvalidRequest
	}
	root, err := existingDirectory(rootPath)
	if err != nil {
		return KnowledgeBase{}, err
	}
	return s.repo.Create(ctx, KnowledgeBase{OwnerID: ownerID, Name: name, RootPath: root})
}

func (s *Service) List(ctx context.Context, ownerID string) ([]KnowledgeBase, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("knowledge base service is unavailable")
	}
	return s.repo.List(ctx, ownerID)
}

func (s *Service) Update(ctx context.Context, ownerID, id, name, rootPath string) (KnowledgeBase, error) {
	if s == nil || s.repo == nil {
		return KnowledgeBase{}, errors.New("knowledge base service is unavailable")
	}
	current, err := s.repo.Get(ctx, ownerID, id)
	if err != nil {
		return KnowledgeBase{}, err
	}
	name = strings.TrimSpace(name)
	rootPath = strings.TrimSpace(rootPath)
	if name == "" {
		name = current.Name
	}
	if rootPath == "" {
		rootPath = current.RootPath
	}
	root, err := existingDirectory(rootPath)
	if err != nil {
		return KnowledgeBase{}, err
	}
	current.Name, current.RootPath, current.UpdatedAt = name, root, time.Now().UTC()
	return s.repo.Update(ctx, current)
}

func (s *Service) Delete(ctx context.Context, ownerID, id string) error {
	if s == nil || s.repo == nil {
		return errors.New("knowledge base service is unavailable")
	}
	return s.repo.Delete(ctx, ownerID, id)
}

func (s *Service) getOwned(ctx context.Context, ownerID, id string) (KnowledgeBase, string, error) {
	if s == nil || s.repo == nil {
		return KnowledgeBase{}, "", errors.New("knowledge base service is unavailable")
	}
	item, err := s.repo.Get(ctx, ownerID, id)
	if err != nil {
		return KnowledgeBase{}, "", err
	}
	root, err := existingDirectory(item.RootPath)
	if err != nil {
		return KnowledgeBase{}, "", err
	}
	return item, root, nil
}

func (s *Service) Tree(ctx context.Context, ownerID, id string) ([]FileEntry, error) {
	_, root, err := s.getOwned(ctx, ownerID, id)
	if err != nil {
		return nil, err
	}
	entries := make([]FileEntry, 0)
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		entries = append(entries, FileEntry{
			Path: filepath.ToSlash(relative), Name: entry.Name(), IsDir: entry.IsDir(),
			Size: info.Size(), ModifiedAt: info.ModTime(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Path) < strings.ToLower(entries[j].Path)
	})
	return entries, nil
}

func (s *Service) ReadFile(ctx context.Context, ownerID, id, relativePath string) (string, error) {
	_, root, err := s.getOwned(ctx, ownerID, id)
	if err != nil {
		return "", err
	}
	path, err := resolveWithin(root, relativePath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", ErrNotFound
		}
		return "", err
	}
	if info.IsDir() {
		return "", ErrInvalidRequest
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(data) > maxEditableFileSize {
		return "", ErrFileTooLarge
	}
	if !utf8.Valid(data) || !isTextFile(path) {
		return "", ErrBinaryFile
	}
	return string(data), nil
}

func (s *Service) WriteFile(ctx context.Context, ownerID, id, relativePath, content string) error {
	return s.writeFile(ctx, ownerID, id, relativePath, content, false, false)
}

// CreateFile 仅创建不存在的文本文件，不会覆盖已有文件。
func (s *Service) CreateFile(ctx context.Context, ownerID, id, relativePath, content string) error {
	return s.writeFile(ctx, ownerID, id, relativePath, content, true, false)
}

// UpdateFile 仅修改已存在的文本文件，不会隐式创建文件。
func (s *Service) UpdateFile(ctx context.Context, ownerID, id, relativePath, content string) error {
	return s.writeFile(ctx, ownerID, id, relativePath, content, false, true)
}

func (s *Service) writeFile(ctx context.Context, ownerID, id, relativePath, content string, createOnly, updateOnly bool) error {
	_, root, err := s.getOwned(ctx, ownerID, id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(relativePath) == "" {
		return ErrInvalidRequest
	}
	if len(content) > maxEditableFileSize {
		return ErrFileTooLarge
	}
	if !utf8.ValidString(content) || !isTextFile(relativePath) {
		return ErrBinaryFile
	}
	path, err := resolveWithin(root, relativePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if createOnly {
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if os.IsExist(err) {
				return ErrFileExists
			}
			return err
		}
		defer file.Close()
		_, err = file.WriteString(content)
		return err
	}
	if updateOnly {
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				return ErrNotFound
			}
			return err
		}
		if info.IsDir() {
			return ErrInvalidRequest
		}
	}
	return os.WriteFile(path, []byte(content), 0o600)
}

func (s *Service) DeleteFile(ctx context.Context, ownerID, id, relativePath string) error {
	_, root, err := s.getOwned(ctx, ownerID, id)
	if err != nil {
		return err
	}
	path, err := resolveWithin(root, relativePath)
	if err != nil {
		return err
	}
	if path == root {
		return ErrInvalidRequest
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	return nil
}

func (s *Service) Paths(ctx context.Context, ownerID string) ([]KnowledgeBase, error) {
	return s.List(ctx, ownerID)
}

func existingDirectory(value string) (string, error) {
	absolute, err := filepath.Abs(filepath.Clean(value))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", ErrNotDirectory
	}
	return filepath.EvalSymlinks(absolute)
}

func resolveWithin(root, relative string) (string, error) {
	relative = strings.TrimSpace(relative)
	if relative == "" || filepath.IsAbs(relative) {
		return "", ErrInvalidPath
	}
	candidate := filepath.Clean(filepath.Join(root, filepath.FromSlash(relative)))
	relativeToRoot, err := filepath.Rel(root, candidate)
	if err != nil || relativeToRoot == ".." || strings.HasPrefix(relativeToRoot, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	if info, statErr := os.Stat(candidate); statErr == nil {
		resolved, evalErr := filepath.EvalSymlinks(candidate)
		if evalErr != nil {
			return "", evalErr
		}
		resolvedRelative, relErr := filepath.Rel(root, resolved)
		if relErr != nil || resolvedRelative == ".." || strings.HasPrefix(resolvedRelative, ".."+string(filepath.Separator)) {
			return "", ErrInvalidPath
		}
		_ = info
	} else if !os.IsNotExist(statErr) {
		return "", statErr
	}
	return candidate, nil
}

func isTextFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".txt", ".json", ".yaml", ".yml", ".csv", ".toml", ".xml", ".html", ".css", ".js", ".ts", ".go", ".sql", ".sh":
		return true
	default:
		return false
	}
}

func describePathError(path string, err error) error {
	return fmt.Errorf("knowledge base path %q: %w", path, err)
}
