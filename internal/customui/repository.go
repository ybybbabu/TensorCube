package customui

import (
	"context"
	"errors"
)

var (
	ErrNotFound       = errors.New("interface: not found")
	ErrInvalidRequest = errors.New("interface: invalid request")
	ErrInvalidSchema  = errors.New("interface: invalid schema")
	ErrConflict       = errors.New("interface: version conflict")
)

// Repository 持久化用户界面文档，并要求每个操作显式携带 owner。
type Repository interface {
	CreateInterface(context.Context, Interface) (Interface, error)
	GetInterface(context.Context, string, string) (Interface, error)
	ListInterfaces(context.Context, string) ([]Interface, error)
	UpdateInterface(context.Context, Interface) (Interface, error)
	DeleteInterface(context.Context, string, string) error
	// GetInterfaceSettings / SaveInterfaceSettings persist deployment-level
	// interface settings (the embed allow-list) in a single row.
	GetInterfaceSettings(context.Context) (InterfaceSettings, error)
	SaveInterfaceSettings(context.Context, InterfaceSettings) (InterfaceSettings, error)
}
