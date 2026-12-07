package speech

import "encoding/json"

func voiceName(config string) string {
	var parsed struct {
		Voice string `json:"voice"`
	}
	if err := json.Unmarshal([]byte(config), &parsed); err != nil {
		return defaultVoice
	}
	if parsed.Voice == "" {
		return defaultVoice
	}
	return parsed.Voice
}
