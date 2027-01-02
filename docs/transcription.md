# Transcription

`transcribe_media` gives an agent the speech of an audio or a video as text. zapgate does not transcribe by itself. It sends the file to a transcription service that you choose: one on your own machine, or a provider.

Without a service, the tool does not appear.

## Plug in a service

The service must answer the transcription request of the OpenAI API. Set its full URL in `deploy/.env`:

| Variable | Default | What it does |
| --- | --- | --- |
| `ZAPGATE_TRANSCRIPTION_URL` | (empty) | The full URL of the service, with the path. Empty: `transcribe_media` does not appear |
| `ZAPGATE_TRANSCRIPTION_KEY` | (empty) | The key of the service. zapgate sends it as a bearer token |
| `ZAPGATE_TRANSCRIPTION_MODEL` | (empty) | The model name. Empty: zapgate sends no model, and the service uses its own |

Then start zapgate again, with the same `-f` files that you used the first time:

```bash
docker compose up -d
```

A client that is already connected sees the new tool after it connects again.

### A provider

Most providers need a key and a model. For example, with OpenAI:

```bash
ZAPGATE_TRANSCRIPTION_URL=https://api.openai.com/v1/audio/transcriptions
ZAPGATE_TRANSCRIPTION_KEY=<your key>
ZAPGATE_TRANSCRIPTION_MODEL=gpt-transcribe
```

Groq has the same API in `https://api.groq.com/openai/v1/audio/transcriptions`, with models such as `whisper-large-v3-turbo`.

### Your own machine

With a service on your own machine, the audio does not leave it. Any server with the OpenAI transcription API works, such as [speaches](https://speaches.ai) or your own script. Some servers need a model name too: speaches refuses a request without `ZAPGATE_TRANSCRIPTION_MODEL`, and you download the model there first.

The container of zapgate must reach the service. `localhost` inside the container is the container itself, so use one of these addresses:

- **The service runs in a container:** put it in the same Docker network, and use its name, for example `http://speaches:8000/v1/audio/transcriptions`.
- **The service runs on the host, with Docker Desktop:** use `http://host.docker.internal:<port>`, with the path of the service.
- **The service runs on the host, with Docker on Linux:** let it listen on the gateway address of the Docker network of zapgate, and use that address. A firewall on the host must let the containers in. This command shows the address:

```bash
docker network inspect zapgate_default --format '{{(index .IPAM.Config 0).Gateway}}'
```

Do not let the service listen on a public address. An `http` URL works only for a loopback, private or CGNAT address. Any other address needs `https`, because the audio and the key travel in the request.

## The request

zapgate sends a `POST` with a `multipart/form-data` body:

| Field | Content |
| --- | --- |
| `file` | The file as WhatsApp delivered it, with its name and media type. A voice note is Ogg with Opus |
| `response_format` | `json` |
| `model` | `ZAPGATE_TRANSCRIPTION_MODEL`, when it is set |

The service answers with status `200` and a JSON object with the field `text`. An empty `text` means that the file has no speech. Any other status is a failure. zapgate does not follow a redirect.

To test a service without zapgate:

```bash
curl -sS <url> -F file=@voice.ogg -F response_format=json
```

Add `-F model=<name>` and `-H 'Authorization: Bearer <key>'` when the service needs them. The answer:

```json
{"text": "The order arrives on Tuesday."}
```

zapgate sends no language. A service that does not detect the language well needs its own default.

## How the tool works

- zapgate sends a file only when an agent calls `transcribe_media`. It never transcribes by itself.
- The text stays in `app.db` with the message. A second call gives the same text at once, without the service. The retention of the account deletes the text with the message.
- A call waits up to 45 seconds. After that, the transcription continues, and the tool tells the agent to call again. The service has 10 minutes for each file.
- zapgate sends at most 2 files at the same time. The others wait.
- A failure is not kept with the message. When the service fails after a call stopped waiting, the next call tells the failure, for up to 5 minutes, and the call after it tries again. In all other cases, the next call tries again.
- A long text comes in pages: follow `next_cursor`.
- The tool is for audio, video, and documents with an audio or video type. It is a read tool, so a read-only access has it.

The text comes in the field `third_party`, because other people said it. A machine wrote it, so names and numbers can be wrong.

## When it fails

| The tool says | What to check |
| --- | --- |
| `the transcription service did not answer` | The service is on, and the container of zapgate reaches the address |
| `has a public address, so its URL must use https` | The URL starts with `http`, and its address is on the internet |
| `answered 401` or `403` | The key |
| `answered 404` | The path in the URL, or the model name |
| `answered 400` or `422` | The model name, or a file type that the service does not read |
| `answered 413` | The size limit of the service |
| `answered without a JSON text` | The URL is not a transcription endpoint |

The log of zapgate has the reason that the service gave:

```bash
docker compose logs zapgate
```
