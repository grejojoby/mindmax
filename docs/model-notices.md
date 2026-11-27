# AI models and providers

Mindmax ships **no model weights**. AI features call services the person running Mindmax chooses and pays for, under
that provider's own terms, and only after the matching permission is turned on in AI settings.

| Feature | Default provider and model | Alternatives | What is sent |
| --- | --- | --- | --- |
| Meeting transcription | FastRouter, `openai/gpt-transcribe` | Sarvam batch speech-to-text (speaker labels); on the Mac, Apple's on-device speech | Meeting audio |
| Minutes, Ask AI, agents | The text model set in AI settings (OpenAI-compatible endpoint) | On the Mac, Apple's on-device language model for minutes | Transcript or note text the feature needs |
| Meaning search | The embedding model set in AI settings | — | Note text, in chunks |

The deploying person is responsible for each provider's terms, data-processing agreements and data residency. Apple's
on-device models run on the Mac and send nothing. OpenAI has said it will retire `gpt-4o-transcribe` and its diarize
model on 26 February 2027; AI settings warn about a retiring model.
