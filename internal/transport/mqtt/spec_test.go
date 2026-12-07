package mqtt

import "testing"

func TestTopicsMapping(t *testing.T) {
	topics := Topics{}

	cases := []struct {
		name string
		got  string
		want string
	}{
		{
			name: "user commands",
			got:  topics.UserCommands("user_123"),
			want: "users/user_123/commands",
		},
		{
			name: "device commands",
			got:  topics.DeviceCommands("device-edge-7"),
			want: "devices/device-edge-7/commands",
		},
		{
			name: "conversation events",
			got:  topics.ConversationEvents("conv_456"),
			want: "conversations/conv_456/events",
		},
		{
			name: "turn audio",
			got:  topics.TurnAudio("turn-789"),
			want: "turns/turn-789/audio",
		},
		{
			name: "turn control",
			got:  topics.TurnControl("turn-789"),
			want: "turns/turn-789/control",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("topic = %q, want %q", tc.got, tc.want)
			}
		})
	}
}

func TestIsTopicSegmentSafe(t *testing.T) {
	cases := []struct {
		segment string
		want    bool
	}{
		{segment: "user_123", want: true},
		{segment: "device-edge-7", want: true},
		{segment: "", want: false},
		{segment: "tenant/user", want: false},
		{segment: "device+", want: false},
		{segment: "turn#", want: false},
		{segment: "bad\x00id", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.segment, func(t *testing.T) {
			if got := IsTopicSegmentSafe(tc.segment); got != tc.want {
				t.Fatalf("IsTopicSegmentSafe(%q) = %v, want %v", tc.segment, got, tc.want)
			}
		})
	}
}
