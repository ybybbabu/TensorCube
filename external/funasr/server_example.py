from funasr import AutoModel
import soundfile

model = AutoModel(model="paraformer-zh-streaming")

speech, sr = soundfile.read("asr_example_zh.wav")
chunk_size = [0, 10, 5]          # 600ms display, 300ms lookahead
chunk_stride = chunk_size[1] * 960  # 9600 samples per chunk

cache = {}
total_chunks = int((len(speech) - 1) / chunk_stride + 1)
for i in range(total_chunks):
    chunk = speech[i * chunk_stride:(i + 1) * chunk_stride]
    is_final = (i == total_chunks - 1)

    res = model.generate(input=chunk, cache=cache, is_final=is_final,
                         chunk_size=chunk_size,
                         encoder_chunk_look_back=4,
                         decoder_chunk_look_back=1,
                         disable_pbar=True
                         )
    if res[0]["text"]:
        print(res[0]["text"], end="", flush=True)  # incremental output