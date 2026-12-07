package ws

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"nhooyr.io/websocket"

	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/platform/telemetry"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/speech"
)

type session struct {
	handler    *Handler
	conn       *websocket.Conn
	auth       contracts.AuthContext
	pending    pendingTurns
	active     map[string]*speech.TurnSession
	voiceInput *speech.VoiceInputSession
	voiceTimer *time.Timer
	voiceMu    sync.Mutex
	events     <-chan contracts.Event
	stopEvents func()
	writeMu    sync.Mutex
}

func newSession(handler *Handler, conn *websocket.Conn, auth contracts.AuthContext) *session {
	var events <-chan contracts.Event
	var stopEvents func()
	if handler.app != nil && handler.app.ConversationEvents != nil {
		events, stopEvents = handler.app.ConversationEvents.Subscribe(auth.UserID)
	}
	return &session{
		handler:    handler,
		conn:       conn,
		auth:       auth,
		pending:    pendingTurns{},
		active:     make(map[string]*speech.TurnSession),
		events:     events,
		stopEvents: stopEvents,
	}
}

func (s *session) run(ctx context.Context, speechState bool) error {
	defer func() {
		s.voiceMu.Lock()
		if s.voiceTimer != nil {
			s.voiceTimer.Stop()
			s.voiceTimer = nil
		}
		voiceInput := s.voiceInput
		s.voiceInput = nil
		s.voiceMu.Unlock()
		if voiceInput != nil {
			_ = voiceInput.Close(context.Background())
		}
	}()
	if s.stopEvents != nil {
		defer s.stopEvents()
	}
	var speechUpdates <-chan capabilities.SpeechAvailability
	if speechState && s.handler.app.SpeechSettings != nil {
		updates, unsubscribe := s.handler.app.SpeechSettings.SubscribeAvailability()
		speechUpdates = updates
		defer unsubscribe()
	}
	if s.events != nil || speechUpdates != nil {
		eventCtx, cancel := context.WithCancel(ctx)
		eventDone := make(chan struct{})
		go func() {
			defer close(eventDone)
			var previous *capabilities.SpeechAvailability
			for {
				var event contracts.Event
				select {
				case <-eventCtx.Done():
					return
				case next, ok := <-s.events:
					if !ok {
						return
					}
					event = next
				case state := <-speechUpdates:
					if previous != nil && state == *previous {
						continue
					}
					previous = &state
					event = contracts.Event{
						ID: telemetry.NewEventID(), Type: contracts.EventSpeechAvailabilityChanged,
						Payload: state, CreatedAt: time.Now().UTC(),
					}
				}
				if err := s.writeEvent(eventCtx, event); err != nil {
					_ = s.conn.Close(websocket.StatusInternalError, err.Error())
					return
				}
			}
		}()
		defer func() {
			cancel()
			select {
			case <-eventDone:
			case <-time.After(time.Second):
			}
		}()
	}
	for {
		messageType, data, err := s.conn.Read(ctx)
		if err != nil {
			if websocket.CloseStatus(err) != -1 {
				return nil
			}
			return err
		}
		if messageType == websocket.MessageBinary {
			if err := s.handleBinaryAudio(ctx, data); err != nil {
				return err
			}
			continue
		}

		cmd, err := decodeCommand(data)
		if err != nil {
			if err := s.writeFailure(ctx, cmd.ID, "command", err.Error(), false); err != nil {
				return err
			}
			continue
		}

		if err := s.dispatchWithSpan(ctx, cmd); err != nil {
			return err
		}
	}
}

func (s *session) writeEvent(ctx context.Context, event contracts.Event) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return writeEvent(ctx, s.conn, event)
}

func (s *session) writeFailure(ctx context.Context, correlationID string, stage string, message string, retryable bool) error {
	traceID := telemetry.TraceID(ctx)
	return s.writeEvent(ctx, contracts.Event{
		ID:            telemetry.NewEventID(),
		CorrelationID: correlationID,
		Type:          contracts.EventTurnFailed,
		TraceID:       traceID,
		Payload: contracts.TurnFailedPayload{
			Stage:       stage,
			Retryable:   retryable,
			UserMessage: message,
			TraceID:     traceID,
		},
		CreatedAt: time.Now().UTC(),
	})
}

func (s *session) dispatchWithSpan(ctx context.Context, cmd commandEnvelope) error {
	commandCtx, span := telemetry.Tracer("voice-agent-system/internal/transport/ws").Start(ctx, "ws.command")
	defer span.End()
	span.SetAttributes(attribute.String("command.type", string(cmd.Type)))
	return s.dispatch(commandCtx, cmd)
}

// applyTurnOutputCap copies the client's per-model output cap onto the
// selected provider. The provider object already carries a value when the
// model catalog has one, so the separate payload field only acts as a
// fallback for clients that send the cap without a full provider record.
func applyTurnOutputCap(selected *provider.LLMProviderConfig, payloadCap int) {
	if selected == nil || payloadCap <= 0 || selected.MaxOutputTokens > 0 {
		return
	}
	selected.MaxOutputTokens = payloadCap
}

// handleBinaryAudio routes an incoming binary audio frame ([0xA1][seq:4 BE]
// + raw audio bytes) to the connection's pending audio turn. Audio framing
// replaced the base64-in-JSON AppendAudioChunk command.
func (s *session) handleBinaryAudio(ctx context.Context, data []byte) error {
	const audioFrameTypeInput uint8 = 0xA1
	if len(data) < 5 {
		return s.writeFailure(ctx, "", "command", "audio frame shorter than its header", false)
	}
	if data[0] != audioFrameTypeInput {
		return s.writeFailure(ctx, "", "command", fmt.Sprintf("unknown binary frame type 0x%02x", data[0]), false)
	}
	sequence := int(binary.BigEndian.Uint32(data[1:5]))
	audio := data[5:]
	s.voiceMu.Lock()
	voiceInput := s.voiceInput
	s.voiceMu.Unlock()
	if voiceInput != nil {
		if err := voiceInput.WriteRawAudio(ctx, sequence, audio); err != nil {
			return s.writeFailure(ctx, "", "asr", err.Error(), false)
		}
		return nil
	}
	_, pending, ok := s.audioPending()
	if !ok || pending.session == nil {
		return s.writeFailure(ctx, "", "turn", "missing pending audio turn", false)
	}
	if err := pending.session.WriteAudio(ctx, provider.AudioChunk{
		Sequence:   sequence,
		Codec:      pending.codec,
		SampleRate: pending.sampleRate,
		Channels:   pending.channels,
		Data:       audio,
	}); err != nil {
		return s.writeFailure(ctx, "", "asr", err.Error(), false)
	}
	_ = s.writeEvent(ctx, contracts.Event{
		ID:             telemetry.NewEventID(),
		CorrelationID:  pending.commandID,
		Type:           contracts.EventAudioAccepted,
		ConversationID: pending.conversationID,
		TraceID:        telemetry.TraceID(ctx),
		Payload:        map[string]any{"sequence": sequence},
		CreatedAt:      time.Now().UTC(),
	})
	return nil
}

// audioPending finds the single turn on this connection that accepts audio
// input. Binary frames carry no turn id by design; one connection drives at
// most one audio turn (maxPendingTurns already forbids parallel audio).
func (s *session) audioPending() (string, pendingTurn, bool) {
	for key, turn := range s.pending {
		if turn.session != nil && turn.codec != "" {
			return key, turn, true
		}
	}
	// Fallback: the only pending turn at all.
	if len(s.pending) == 1 {
		for key, turn := range s.pending {
			return key, turn, true
		}
	}
	return "", pendingTurn{}, false
}

func (s *session) dispatch(ctx context.Context, cmd commandEnvelope) error {
	commandAuth := s.auth
	commandAuth.TraceID = telemetry.TraceID(ctx)

	switch cmd.Type {
	case contracts.CommandStartVoiceInput:
		return s.startVoiceInput(ctx, cmd)
	case contracts.CommandStopVoiceInput:
		return s.handleStopVoiceInput(ctx, cmd)
	case contracts.CommandStartTurn:
		payload, err := decodeStartTurnPayload(cmd)
		if err != nil {
			return s.writeFailure(ctx, cmd.ID, "command", err.Error(), false)
		}
		if payload.AudioText == "" && len(payload.Images) == 0 {
			key, err := pendingKey(cmd)
			if err != nil {
				return s.writeFailure(ctx, cmd.ID, "command", err.Error(), false)
			}
			if s.pending.exists(key) {
				return s.writeFailure(ctx, cmd.ID, "command", "pending turn already exists", false)
			}
			if s.pending.len() >= maxPendingTurns {
				return s.writeFailure(ctx, cmd.ID, "command", "too many pending turns", false)
			}
			conv, err := s.handler.resolveConversation(ctx, s.auth.UserID, payload.AgentID, cmd.ConversationID)
			if err != nil {
				return s.writeFailure(ctx, cmd.ID, "conversation", err.Error(), false)
			}
			if payload.ToolPermissionMode == "" {
				payload.ToolPermissionMode = conv.ToolPermissionMode
			}
			applyTurnOutputCap(payload.Provider, payload.MaxOutputTokens)
			turnSession, err := s.handler.startStreamingTurn(ctx, commandAuth, commandID(cmd), conv.ID, payload.AgentID, "", payload.OutputMode, payload.Codec, payload.SampleRate, payload.Channels, payload.ProviderID, payload.Model, payload.Provider, payload.ToolPermissionMode, payload.ReferenceContext, payload.Images, nil)
			if err != nil {
				return s.writeFailure(ctx, cmd.ID, "turn", err.Error(), false)
			}
			s.pending.put(key, pendingTurn{
				commandID:      commandID(cmd),
				conversationID: conv.ID,
				agentID:        payload.AgentID,
				codec:          payload.Codec,
				sampleRate:     payload.SampleRate,
				channels:       payload.Channels,
				session:        turnSession,
			})
			s.active[key] = turnSession
			return nil
		}
		conv, err := s.handler.resolveConversation(ctx, s.auth.UserID, payload.AgentID, cmd.ConversationID)
		if err != nil {
			return s.writeFailure(ctx, cmd.ID, "conversation", err.Error(), false)
		}
		if payload.ToolPermissionMode == "" {
			payload.ToolPermissionMode = conv.ToolPermissionMode
		}
		applyTurnOutputCap(payload.Provider, payload.MaxOutputTokens)
		turnSession, err := s.handler.startStreamingTurn(ctx, commandAuth, commandID(cmd), conv.ID, payload.AgentID, payload.AudioText, payload.OutputMode, payload.Codec, payload.SampleRate, payload.Channels, payload.ProviderID, payload.Model, payload.Provider, payload.ToolPermissionMode, payload.ReferenceContext, payload.Images, nil)
		if err != nil {
			return s.writeFailure(ctx, cmd.ID, "turn", err.Error(), false)
		}
		turnKey, keyErr := pendingKey(cmd)
		if keyErr != nil {
			return s.writeFailure(ctx, cmd.ID, "command", keyErr.Error(), false)
		}
		s.pending.put(turnKey, pendingTurn{
			commandID: commandID(cmd), conversationID: conv.ID, agentID: payload.AgentID,
			session: turnSession,
		})
		s.active[turnKey] = turnSession
		if err := turnSession.StartText(payload.AudioText); err != nil {
			s.pending.delete(turnKey)
			delete(s.active, turnKey)
			// StartText may fail while publishing the final transcript or
			// starting the agent. Close the session so its timer, provider
			// resources, and durable turn state cannot be left running.
			_ = turnSession.Close(context.Background())
			return s.writeFailure(ctx, cmd.ID, "turn", err.Error(), false)
		}
		return nil
	case contracts.CommandCommitAudio:
		key, err := pendingKey(cmd)
		if err != nil {
			return s.writeFailure(ctx, cmd.ID, "command", err.Error(), false)
		}
		pending, ok := s.pending.get(key)
		if !ok {
			return s.writeFailure(ctx, cmd.ID, "command", "missing pending turn", false)
		}
		if pending.session == nil {
			return s.writeFailure(ctx, cmd.ID, "turn", "missing streaming turn session", false)
		}
		if err := pending.session.EndInput(ctx); err != nil {
			return s.writeFailure(ctx, pending.commandID, "asr", err.Error(), true)
		}
		s.pending.delete(key)
		return nil
	case contracts.CommandToolApprovalResponse:
		key, err := pendingKey(cmd)
		if err != nil {
			return s.writeFailure(ctx, cmd.ID, "command", err.Error(), false)
		}
		payload, err := decodeToolApprovalResponsePayload(cmd)
		if err != nil {
			return s.writeFailure(ctx, cmd.ID, "command", err.Error(), false)
		}
		decision, _ := provider.ParsePermissionDecision(payload.Decision)
		if turnSession, ok := s.active[key]; ok && turnSession != nil {
			if !turnSession.ResolveToolApproval(payload.ID, decision) {
				return s.writeFailure(ctx, cmd.ID, "approval", "approval request is no longer waiting", false)
			}
			return nil
		}
		if err := s.handler.app.ConversationHost.ResolveToolApproval(s.auth.UserID, key, payload.ID, decision); err != nil {
			return s.writeFailure(ctx, cmd.ID, "approval", err.Error(), false)
		}
		return nil
	case contracts.CommandCancelTurn:
		key, err := pendingKey(cmd)
		if err != nil {
			return s.writeFailure(ctx, cmd.ID, "command", err.Error(), false)
		}
		s.pending.delete(key)
		if turnSession, ok := s.active[key]; ok && turnSession != nil {
			return turnSession.Close(ctx)
		}
		if err := s.handler.app.ConversationHost.CancelTurn(ctx, s.auth.UserID, key); err == nil {
			return nil
		}
		// The turn was not started from this browser connection (scheduled
		// task runs, interface automations). It is registered in the host by
		// conversation, so cancel via the conversation id on the envelope.
		if cmd.ConversationID != "" {
			if err := s.handler.app.ConversationHost.CancelConversationTurn(ctx, s.auth.UserID, cmd.ConversationID); err == nil {
				return nil
			}
		}
		return s.writeFailure(ctx, cmd.ID, "turn", "active turn not found", false)
	default:
		return s.writeFailure(ctx, cmd.ID, "command", "unsupported command type", false)
	}
}

const maxVoiceInputDuration = 30 * time.Minute

func (s *session) startVoiceInput(ctx context.Context, cmd commandEnvelope) error {
	s.voiceMu.Lock()
	voiceActive := s.voiceInput != nil
	s.voiceMu.Unlock()
	if voiceActive {
		return s.writeFailure(ctx, cmd.ID, "voice_input", "voice input is already recording", false)
	}
	payload, err := decodeStartVoiceInputPayload(cmd)
	if err != nil {
		return s.writeFailure(ctx, cmd.ID, "voice_input", err.Error(), false)
	}
	sessionID := "voice_" + telemetry.NewEventID()
	voiceInput, err := speech.NewVoiceInputSession(ctx, s.handler.app.CapabilityRegistry(), speech.VoiceInputConfig{
		SessionID: sessionID, ConversationID: cmd.ConversationID, CorrelationID: commandID(cmd),
		Codec: payload.Codec, SampleRate: payload.SampleRate, Channels: payload.Channels,
		ManualPrefix: payload.ManualPrefix,
	}, func(eventCtx context.Context, event contracts.Event) error {
		return s.writeEvent(eventCtx, event)
	})
	if err != nil {
		return s.writeFailure(ctx, cmd.ID, "voice_input", err.Error(), true)
	}
	s.voiceMu.Lock()
	s.voiceInput = voiceInput
	s.voiceMu.Unlock()
	timer := time.AfterFunc(maxVoiceInputDuration, func() {
		_, _ = s.finishVoiceInput(context.Background(), sessionID, "max_duration", "")
	})
	s.voiceMu.Lock()
	s.voiceTimer = timer
	s.voiceMu.Unlock()
	return s.writeEvent(ctx, contracts.Event{
		ID: telemetry.NewEventID(), CorrelationID: commandID(cmd), Type: contracts.EventVoiceInputStarted,
		ConversationID: cmd.ConversationID, Payload: map[string]any{
			"voice_session_id": sessionID, "max_duration_seconds": int(maxVoiceInputDuration / time.Second),
			"manual_prefix": payload.ManualPrefix, "revision": 0, "text": payload.ManualPrefix,
		}, CreatedAt: time.Now().UTC(),
	})
}

func (s *session) handleStopVoiceInput(ctx context.Context, cmd commandEnvelope) error {
	payload, err := decodeStopVoiceInputPayload(cmd)
	if err != nil {
		return s.writeFailure(ctx, cmd.ID, "voice_input", err.Error(), false)
	}
	_, err = s.finishVoiceInput(ctx, payload.VoiceSessionID, payload.Reason, commandID(cmd))
	if err != nil {
		return s.writeFailure(ctx, cmd.ID, "voice_input", err.Error(), true)
	}
	return nil
}

func (s *session) finishVoiceInput(ctx context.Context, sessionID, reason, correlationID string) (string, error) {
	s.voiceMu.Lock()
	voiceInput := s.voiceInput
	if voiceInput == nil || voiceInput.ID() != sessionID {
		s.voiceMu.Unlock()
		return "", errors.New("voice input session not found")
	}
	s.voiceInput = nil
	if s.voiceTimer != nil {
		s.voiceTimer.Stop()
		s.voiceTimer = nil
	}
	s.voiceMu.Unlock()
	text, err := voiceInput.Stop(ctx, reason)
	_ = voiceInput.Close(context.Background())
	if correlationID != "" {
		// Stop events retain the start command correlation so all transcript
		// updates remain attached to one temporary input session.
		_ = correlationID
	}
	return text, err
}
