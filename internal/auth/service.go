package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var (
	// ErrInvalidCredentials 表示登录凭据或令牌不合法。
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrUserExists 表示账号已经被注册。
	ErrUserExists = errors.New("user already exists")
)

// User 表示系统中的认证用户。
type User struct {
	// ID 是用户唯一标识。
	ID string
	// Email 是规范化后的登录账号，字段名保留为 Email 以兼容现有存储结构。
	Email string
	// PasswordHash 是 bcrypt 加密后的密码哈希。
	PasswordHash []byte
	// CreatedAt 是用户创建时间。
	CreatedAt time.Time
}

// Claims 表示访问令牌中用于业务鉴权的声明。
type Claims struct {
	// UserID 是令牌所属用户 ID。
	UserID string
	// SessionID 是令牌所属登录会话 ID。
	SessionID string
}

// Tokens 表示登录成功后返回给客户端的令牌组。
type Tokens struct {
	// AccessToken 用于访问 HTTP、WebSocket、MQTT 等受保护接口。
	AccessToken string `json:"access_token"`
	// RefreshToken 预留用于刷新访问令牌。
	RefreshToken string `json:"refresh_token"`
}

// UserStore 定义认证用户的持久化接口。
type UserStore interface {
	// CreateUser 创建新用户并保存密码哈希。
	CreateUser(ctx context.Context, account string, passwordHash []byte) (User, error)
	// FindByEmail 按账号查找用户。
	FindByEmail(ctx context.Context, account string) (User, error)
}

// UserPreferences stores account-scoped UI preferences that must follow the
// user across browsers and devices.
type UserPreferences struct {
	Theme    string
	Language string
}

// UserPreferencesStore is optional so existing auth store adapters remain
// compatible while persistent stores can provide cross-device preferences.
type UserPreferencesStore interface {
	GetUserPreferences(context.Context, string) (UserPreferences, error)
	SaveUserPreferences(context.Context, string, UserPreferences) error
}

// Service 提供注册、登录和访问令牌校验能力。
type Service struct {
	users     UserStore
	secret    []byte
	tokenTTL  time.Duration
	sessionID func() string
}

// NewService 创建认证服务。
func NewService(users UserStore, secret []byte, tokenTTL time.Duration) *Service {
	return &Service{users: users, secret: secret, tokenTTL: tokenTTL, sessionID: newID}
}

// Register 创建新用户并保存安全密码哈希。
func (s *Service) Register(ctx context.Context, account string, password string) (User, error) {
	normalizedAccount, err := normalizeAccount(account)
	if err != nil {
		return User{}, err
	}
	if len(password) < 12 {
		return User{}, ErrInvalidCredentials
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, err
	}
	return s.users.CreateUser(ctx, normalizedAccount, hash)
}

// Login 校验账号密码并签发访问令牌和刷新令牌。
func (s *Service) Login(ctx context.Context, account string, password string) (Tokens, error) {
	normalizedAccount, err := normalizeAccount(account)
	if err != nil {
		return Tokens{}, ErrInvalidCredentials
	}
	user, err := s.users.FindByEmail(ctx, normalizedAccount)
	if err != nil {
		return Tokens{}, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword(user.PasswordHash, []byte(password)) != nil {
		return Tokens{}, ErrInvalidCredentials
	}
	sessionID := s.sessionID()
	access, err := s.sign(user.ID, sessionID, "access", s.tokenTTL)
	if err != nil {
		return Tokens{}, err
	}
	refresh, err := s.sign(user.ID, sessionID, "refresh", 30*24*time.Hour)
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{AccessToken: access, RefreshToken: refresh}, nil
}

// VerifyAccessToken 校验访问令牌并返回业务可用的声明。
func (s *Service) VerifyAccessToken(ctx context.Context, tokenText string) (Claims, error) {
	token, err := jwt.Parse(tokenText, func(token *jwt.Token) (any, error) {
		return s.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil || !token.Valid {
		return Claims{}, ErrInvalidCredentials
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return Claims{}, ErrInvalidCredentials
	}
	userID, _ := claims["sub"].(string)
	sessionID, _ := claims["sid"].(string)
	tokenType, _ := claims["typ"].(string)
	if userID == "" || sessionID == "" || tokenType != "access" {
		return Claims{}, ErrInvalidCredentials
	}
	return Claims{UserID: userID, SessionID: sessionID}, nil
}

func (s *Service) sign(userID string, sessionID string, tokenType string, ttl time.Duration) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": userID,
		"sid": sessionID,
		"typ": tokenType,
		"iat": now.Unix(),
		"exp": now.Add(ttl).Unix(),
	})
	return token.SignedString(s.secret)
}

// MemoryUserStore 是仅用于测试或本地临时运行的内存用户仓储。
type MemoryUserStore struct {
	mu     sync.Mutex
	byID   map[string]User
	byMail map[string]string
	prefs  map[string]UserPreferences
}

// NewMemoryUserStore 创建内存用户仓储。
func NewMemoryUserStore() *MemoryUserStore {
	return &MemoryUserStore{byID: map[string]User{}, byMail: map[string]string{}, prefs: map[string]UserPreferences{}}
}

func (s *MemoryUserStore) GetUserPreferences(ctx context.Context, userID string) (UserPreferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prefs[userID], nil
}

func (s *MemoryUserStore) SaveUserPreferences(ctx context.Context, userID string, prefs UserPreferences) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prefs[userID] = prefs
	return nil
}

// CreateUser 在内存中创建用户。
func (s *MemoryUserStore) CreateUser(ctx context.Context, account string, passwordHash []byte) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byMail[account]; ok {
		return User{}, ErrUserExists
	}
	user := User{ID: newID(), Email: account, PasswordHash: passwordHash, CreatedAt: time.Now()}
	s.byID[user.ID] = user
	s.byMail[account] = user.ID
	return user, nil
}

// FindByEmail 从内存中按账号查找用户。
func (s *MemoryUserStore) FindByEmail(ctx context.Context, account string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.byMail[account]
	user, ok := s.byID[id]
	if !ok {
		return User{}, ErrInvalidCredentials
	}
	return user, nil
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "id_fallback"
	}
	return "id_" + hex.EncodeToString(b[:])
}

func normalizeAccount(account string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(account))
	if len(normalized) < 3 || strings.ContainsAny(normalized, " \t\r\n/\\") {
		return "", ErrInvalidCredentials
	}
	return normalized, nil
}
