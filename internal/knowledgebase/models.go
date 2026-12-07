package knowledgebase

import "time"

// KnowledgeBase 表示当前用户注册的知识库目录。
type KnowledgeBase struct {
	ID        string
	OwnerID   string
	Name      string
	RootPath  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FileEntry 是知识库目录树中的一个节点。
type FileEntry struct {
	Path       string
	Name       string
	IsDir      bool
	Size       int64
	ModifiedAt time.Time
}
