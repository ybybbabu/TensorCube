package mqtt

import "strings"

// Topics 定义承载共享命令和事件信封的 MQTT 主题命名空间。
type Topics struct{}

// UserCommands 返回用户级命令主题。
func (Topics) UserCommands(userID string) string {
	return "users/" + userID + "/commands"
}

// DeviceCommands 返回设备级命令主题。
func (Topics) DeviceCommands(deviceID string) string {
	return "devices/" + deviceID + "/commands"
}

// ConversationEvents 返回会话事件主题。
func (Topics) ConversationEvents(conversationID string) string {
	return "conversations/" + conversationID + "/events"
}

// TurnAudio 返回轮次音频主题。
func (Topics) TurnAudio(turnID string) string {
	return "turns/" + turnID + "/audio"
}

// TurnControl 返回轮次控制主题。
func (Topics) TurnControl(turnID string) string {
	return "turns/" + turnID + "/control"
}

// IsTopicSegmentSafe 判断标识符是否可安全作为单个 MQTT 主题路径片段。
func IsTopicSegmentSafe(segment string) bool {
	return segment != "" && !strings.ContainsAny(segment, "/+#\x00")
}
