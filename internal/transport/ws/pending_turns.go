package ws

import "voice-agent-system/internal/speech"

type pendingTurn struct {
	commandID      string
	conversationID string
	agentID        string
	codec          string
	sampleRate     int
	channels       int
	audioChunks    [][]byte
	session        *speech.TurnSession
}

type pendingTurns map[string]pendingTurn

const maxPendingTurns = 8

func (p pendingTurns) put(key string, turn pendingTurn) {
	p[key] = turn
}

func (p pendingTurns) get(key string) (pendingTurn, bool) {
	turn, ok := p[key]
	return turn, ok
}

func (p pendingTurns) delete(key string) {
	delete(p, key)
}

func (p pendingTurns) exists(key string) bool {
	_, ok := p[key]
	return ok
}

func (p pendingTurns) len() int {
	return len(p)
}
