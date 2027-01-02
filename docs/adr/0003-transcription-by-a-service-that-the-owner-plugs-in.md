# Transcription by a service that the owner plugs in

People send voice notes in WhatsApp, and an agent cannot read them. `download_media` gives the agent a link to the file, but most agents have no program that turns speech into text. They skip the audio, or they start another system only to transcribe it.

zapgate gets a tool, `transcribe_media`, that returns the speech as text. An external service does the transcription.

## Decisions

- **The service is outside zapgate.** A speech model needs hundreds of megabytes, and a GPU to be fast. zapgate stays one static binary, and the owner chooses between privacy, quality and price.
- **The format is the transcription request of the OpenAI API.** Providers and local servers already speak it, so most owners write no code. An owner with another program writes a small HTTP server in front of it.
- **Three variables: URL, key and model.** The URL is complete, with the path, because local servers use different paths. Without a URL, the tool does not appear, so an agent never sees a tool that cannot work.
- **Only on request.** zapgate transcribes when an agent asks. A busy group sends many audios that no agent reads, and each one costs money or GPU time. It also means that no audio leaves zapgate without a call.
- **The text stays with the message in `app.db`.** The same audio is asked about more than once. The retention deletes the text with the message.
- **A call waits 45 seconds, and the work continues after it.** Many MCP clients end a call after 60 seconds. The tool answers before that and tells the agent to call again. The work belongs to the server and not to the call, so nothing is lost.

## Considered options

- **A model inside the container:** the image grows by hundreds of megabytes for everybody, and it has no GPU on most hosts.
- **Running a command of the owner:** the container is read-only and has no such program, and a command from the configuration is a larger risk than an HTTP request.
- **Transcribing each audio when it arrives:** the answer is faster, but every audio of every chat goes to the service.
- **The text in `get_messages`:** the agent would see it without a second tool. It makes the responses larger, and the text exists only after a call. It is possible later, because the text is already in the database.

## Consequences

- The owner decides who hears the audio. With a provider, the voice of other people leaves the server of the owner.
- The transcript is third-party data, like the text of a message. It comes in `third_party`.
- The database has a new column, so this version is a minor version.
- zapgate sends no language. The service detects it or has its own default.
