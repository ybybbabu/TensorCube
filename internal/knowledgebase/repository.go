package knowledgebase

import (
	"context"
	"errors"
)

var (
	ErrNotFound       = errors.New("knowledge base: not found")
	ErrInvalidPath    = errors.New("knowledge base: invalid path")
	ErrNotDirectory   = errors.New("knowledge base: root path is not a directory")
	ErrBinaryFile     = errors.New("knowledge base: binary files cannot be edited")
	ErrFileTooLarge   = errors.New("knowledge base: file exceeds the size limit")
	ErrInvalidRequest = errors.New("knowledge base: invalid request")
	ErrFileExists     = errors.New("knowledge base: file already exists")
)

// Repository 持久化知识库注册信息。
type Repository interface {
	Create(context.Context, KnowledgeBase) (KnowledgeBase, error)
	Get(context.Context, string, string) (KnowledgeBase, error)
	List(context.Context, string) ([]KnowledgeBase, error)
	Update(context.Context, KnowledgeBase) (KnowledgeBase, error)
	Delete(context.Context, string, string) error
}
