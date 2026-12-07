package audio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// PutInput 表示写入音频对象所需的参数。
type PutInput struct {
	// TurnID 是音频所属的语音交互轮次 ID。
	TurnID string
	// Purpose 表示音频用途，例如 input 或 output。
	Purpose string
	// Codec 是音频编码格式。
	Codec string
	// Data 是音频二进制内容。
	Data []byte
	// ExpiresAt 是音频对象过期时间。
	ExpiresAt time.Time
}

// Object 表示已保存的音频对象元数据。
type Object struct {
	// Key 是读取音频对象时使用的安全键名。
	Key string
	// TurnID 是音频所属的语音交互轮次 ID。
	TurnID string
	// Purpose 表示音频用途，例如 input 或 output。
	Purpose string
	// Codec 是音频编码格式。
	Codec string
	// Size 是音频字节数。
	Size int
	// ExpiresAt 是音频对象过期时间。
	ExpiresAt time.Time
}

// FilesystemStore 使用本地文件系统保存音频对象。
type FilesystemStore struct {
	root    string
	mu      sync.Mutex
	objects map[string]Object
}

// NewFilesystemStore 创建本地文件音频存储。
func NewFilesystemStore(root string) *FilesystemStore {
	return &FilesystemStore{root: root, objects: map[string]Object{}}
}

// Put 写入音频对象并返回元数据。
func (s *FilesystemStore) Put(ctx context.Context, input PutInput) (Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return Object{}, err
	}
	key := "audio_" + randomHex() + ".bin"
	path := filepath.Join(s.root, key)
	if err := os.WriteFile(path, input.Data, 0o600); err != nil {
		return Object{}, err
	}
	object := Object{Key: key, TurnID: input.TurnID, Purpose: input.Purpose, Codec: input.Codec, Size: len(input.Data), ExpiresAt: input.ExpiresAt}
	s.objects[key] = object
	return object, nil
}

// Get 按安全键名读取音频对象内容。
func (s *FilesystemStore) Get(ctx context.Context, key string) ([]byte, error) {
	if key == "" {
		return nil, errors.New("empty audio key")
	}
	if filepath.Clean(key) != key || filepath.Base(key) != key {
		return nil, errors.New("invalid audio key")
	}
	s.mu.Lock()
	_, ok := s.objects[key]
	s.mu.Unlock()
	if !ok {
		return nil, errors.New("unknown audio key")
	}
	return os.ReadFile(filepath.Join(s.root, key))
}

// DeleteExpired 删除已过期的音频对象并返回删除数量。
func (s *FilesystemStore) DeleteExpired(ctx context.Context, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted := 0
	for key, object := range s.objects {
		if !object.ExpiresAt.IsZero() && object.ExpiresAt.Before(now) {
			if err := os.Remove(filepath.Join(s.root, key)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return deleted, err
			}
			delete(s.objects, key)
			deleted++
		}
	}
	return deleted, nil
}

func randomHex() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "fallback"
	}
	return hex.EncodeToString(b[:])
}
