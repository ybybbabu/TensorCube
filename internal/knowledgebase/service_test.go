package knowledgebase

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

type memoryRepository struct {
	items map[string]KnowledgeBase
}

func (r *memoryRepository) Create(_ context.Context, item KnowledgeBase) (KnowledgeBase, error) {
	item.ID = "kb-1"
	r.items[item.ID] = item
	return item, nil
}
func (r *memoryRepository) Get(_ context.Context, _, id string) (KnowledgeBase, error) {
	item, ok := r.items[id]
	if !ok {
		return KnowledgeBase{}, ErrNotFound
	}
	return item, nil
}
func (r *memoryRepository) List(context.Context, string) ([]KnowledgeBase, error) {
	result := make([]KnowledgeBase, 0, len(r.items))
	for _, item := range r.items {
		result = append(result, item)
	}
	return result, nil
}
func (r *memoryRepository) Update(_ context.Context, item KnowledgeBase) (KnowledgeBase, error) {
	r.items[item.ID] = item
	return item, nil
}
func (r *memoryRepository) Delete(_ context.Context, _, id string) error {
	delete(r.items, id)
	return nil
}

func TestServiceRestrictsFileAccessToRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := &memoryRepository{items: map[string]KnowledgeBase{}}
	service := NewService(repo)
	if _, err := service.Create(context.Background(), "owner", "docs", root); err != nil {
		t.Fatal(err)
	}
	if err := service.WriteFile(context.Background(), "owner", "kb-1", "notes.md", "# hello"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadFile(context.Background(), "owner", "kb-1", "../outside.txt"); err == nil {
		t.Fatal("expected path traversal to fail")
	}
	if err := service.WriteFile(context.Background(), "owner", "kb-1", "image.png", "not an image"); err != ErrBinaryFile {
		t.Fatalf("write binary result = %v, want %v", err, ErrBinaryFile)
	}
}

func TestServiceCreateAndUpdateFileSemantics(t *testing.T) {
	root := t.TempDir()
	repo := &memoryRepository{items: map[string]KnowledgeBase{}}
	service := NewService(repo)
	if _, err := service.Create(context.Background(), "owner", "docs", root); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := service.UpdateFile(ctx, "owner", "kb-1", "notes.md", "missing"); err != ErrNotFound {
		t.Fatalf("update missing file = %v, want %v", err, ErrNotFound)
	}
	if err := service.CreateFile(ctx, "owner", "kb-1", "notes.md", "first"); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateFile(ctx, "owner", "kb-1", "notes.md", "overwrite"); err != ErrFileExists {
		t.Fatalf("create existing file = %v, want %v", err, ErrFileExists)
	}
	if err := service.UpdateFile(ctx, "owner", "kb-1", "notes.md", "updated"); err != nil {
		t.Fatal(err)
	}
	content, err := service.ReadFile(ctx, "owner", "kb-1", "notes.md")
	if err != nil {
		t.Fatal(err)
	}
	if content != "updated" {
		t.Fatalf("updated content = %q, want %q", content, "updated")
	}
}
