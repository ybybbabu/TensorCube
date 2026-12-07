package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"voice-agent-system/internal/provider"
)

// rpcPeer 支持 Agent -> Client 的 ACP 请求，并把客户端响应路由回等待中的 ReAct 步骤。
type rpcPeer struct {
	send    func(message) error
	seq     atomic.Uint64
	mu      sync.Mutex
	pending map[string]chan message
}

func newRPCPeer(send func(message) error) *rpcPeer {
	return &rpcPeer{send: send, pending: make(map[string]chan message)}
}

func (p *rpcPeer) resolve(response message) bool {
	key := string(response.ID)
	var stringID string
	if json.Unmarshal(response.ID, &stringID) == nil {
		key = stringID
	}
	p.mu.Lock()
	waiter := p.pending[key]
	if waiter != nil {
		delete(p.pending, key)
	}
	p.mu.Unlock()
	if waiter == nil {
		return false
	}
	waiter <- response
	return true
}

func (p *rpcPeer) RequestPermission(ctx context.Context, sessionID string, request provider.ApprovalRequest) (provider.PermissionDecision, error) {
	if p == nil || p.send == nil {
		return provider.PermissionRejectOnce, errors.New("ACP client permission channel is unavailable")
	}
	id := fmt.Sprintf("permission-%d", p.seq.Add(1))
	responseCh := make(chan message, 1)
	p.mu.Lock()
	p.pending[id] = responseCh
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}()
	if err := p.send(message{JSONRPC: "2.0", ID: json.RawMessage(fmt.Sprintf("%q", id)), Method: SessionRequestPermission, Params: mustRaw(requestPermissionParams{
		SessionID: sessionID,
		ToolCall: permissionToolCall{
			ToolCallID: request.ID,
			Title:      "Allow " + request.ToolName,
			Name:       request.ToolName,
			RawInput:   decodeJSON(request.Arguments),
		},
		Options: []permissionOption{
			{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "reject_once", Name: "Reject", Kind: "reject_once"},
		},
	})}); err != nil {
		return provider.PermissionRejectOnce, err
	}
	select {
	case <-ctx.Done():
		return provider.PermissionRejectOnce, ctx.Err()
	case response := <-responseCh:
		if response.Error != nil {
			return provider.PermissionRejectOnce, errors.New(response.Error.Message)
		}
		var result requestPermissionResponse
		resultData, err := json.Marshal(response.Result)
		if err != nil {
			return provider.PermissionRejectOnce, err
		}
		if err := json.Unmarshal(resultData, &result); err != nil {
			return provider.PermissionRejectOnce, err
		}
		if result.Outcome.Outcome != "selected" {
			return provider.PermissionRejectOnce, nil
		}
		if result.Outcome.OptionID == "allow_once" || result.Outcome.OptionID == "allow_always" {
			if result.Outcome.OptionID == "allow_always" {
				return provider.PermissionAllowAlways, nil
			}
			return provider.PermissionAllowOnce, nil
		}
		return provider.PermissionRejectOnce, nil
	}
}

func decodeJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return string(raw)
	}
	return value
}
