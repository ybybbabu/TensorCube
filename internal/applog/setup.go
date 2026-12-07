// Package applog configures the process-wide standard logger used by the
// services in this repository.
package applog

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Setup sends standard-library logs to stderr and to logs/<service>.log.
// VOICE_AGENT_LOG_DIR overrides the default directory.
func Setup(service string) (func(), error) {
	service = strings.TrimSpace(service)
	if service == "" {
		service = "service"
	}
	directory := strings.TrimSpace(os.Getenv("VOICE_AGENT_LOG_DIR"))
	if directory == "" {
		directory = "logs"
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(directory, service+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	previousWriter := log.Writer()
	previousFlags := log.Flags()
	previousPrefix := log.Prefix()
	log.SetOutput(io.MultiWriter(os.Stderr, file))
	log.SetFlags(log.LstdFlags | log.Lmicroseconds | log.Lshortfile)
	log.SetPrefix("")
	return func() {
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
		log.SetPrefix(previousPrefix)
		_ = file.Close()
	}, nil
}
