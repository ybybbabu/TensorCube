package sqlite

import (
	"context"
	"time"

	"voice-agent-system/internal/capabilities"
)

func (s *Store) ListSpeechConfigs(ctx context.Context) (map[capabilities.Type]capabilities.Config, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT capability_type, provider, endpoint, output_codec, enabled FROM speech_capabilities`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[capabilities.Type]capabilities.Config)
	for rows.Next() {
		var target capabilities.Type
		var config capabilities.Config
		if err := rows.Scan(&target, &config.Provider, &config.Endpoint, &config.OutputCodec, &config.Enabled); err != nil {
			return nil, err
		}
		result[target] = config
	}
	return result, rows.Err()
}

func (s *Store) SaveSpeechConfig(ctx context.Context, target capabilities.Type, config capabilities.Config) error {
	return retryBusy(ctx, func() error {
		_, err := s.db.ExecContext(ctx, `INSERT INTO speech_capabilities (capability_type, provider, endpoint, output_codec, enabled, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(capability_type) DO UPDATE SET provider=excluded.provider, endpoint=excluded.endpoint,
			output_codec=excluded.output_codec, enabled=excluded.enabled, updated_at=excluded.updated_at`,
			target, config.Provider, config.Endpoint, config.OutputCodec, config.Enabled, time.Now().UTC().Format(time.RFC3339Nano))
		return err
	})
}

var _ capabilities.ConfigStore = (*Store)(nil)
