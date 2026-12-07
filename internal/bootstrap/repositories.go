package bootstrap

import (
	"fmt"

	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/bot"
	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/config"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/knowledgebase"
	"voice-agent-system/internal/storage/sqlite"
)

type Repositories struct {
	Users          auth.UserStore
	Conversations  conversation.Repository
	KnowledgeBases knowledgebase.Repository
	Bots           bot.Repository
	Speech         capabilities.ConfigStore
	Close          func() error
}

func buildRepositories(cfg config.Config) (Repositories, error) {
	switch cfg.Database.Driver {
	case "sqlite":
		store, err := sqlite.Open(cfg.Database.URL)
		if err != nil {
			return Repositories{}, err
		}
		return Repositories{
			Users:          store,
			Conversations:  store,
			KnowledgeBases: store,
			Bots:           store,
			Speech:         store,
			Close:          store.Close,
		}, nil
	default:
		return Repositories{}, fmt.Errorf("unsupported DB driver %q", cfg.Database.Driver)
	}
}
