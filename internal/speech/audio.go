package speech

import (
	"errors"

	provideraudio "voice-agent-system/internal/provider/audio"
)

var errReservedTranscoding = errors.New("speech: input audio requires transcoding")

func normalizeInputAudio(input RunTurnInput) (RunTurnInput, string, error) {
	codec, err := provideraudio.NormalizeCodec(input.Codec)
	if err != nil {
		return input, err.Error(), err
	}
	if provideraudio.RequiresTranscoding(codec) {
		message := "audio codec " + string(codec) + " is reserved but transcoding is not enabled"
		return input, message, errReservedTranscoding
	}
	input.Codec = string(codec)
	return input, "", nil
}
