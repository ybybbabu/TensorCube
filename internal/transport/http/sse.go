package httptransport

import (
	"encoding/json"
	"fmt"
	"net/http"

	"voice-agent-system/internal/contracts"
)

// WriteSSE 将事件序列写成 Server-Sent Events 响应。
func WriteSSE(w http.ResponseWriter, events []contracts.Event) error {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	for _, event := range events {
		data, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\n", event.Type); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return err
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}
	return nil
}
