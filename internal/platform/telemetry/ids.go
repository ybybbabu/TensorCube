package telemetry

import (
	"crypto/rand"
	"encoding/hex"
)

// NewEventID 创建事件唯一标识。
func NewEventID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "event_fallback"
	}
	return "event_" + hex.EncodeToString(b[:])
}
