# VoiceTemplateService

VoiceTemplateService is a small web service. You give it a JSON template,
and it walks a person through filling it in **by voice**. The page reads each
key aloud, listens for the spoken value, and at the end offers the completed
JSON record for download.

```
GET /create?template=patient
        │
        ▼
  page shows the template ──► Start
        │
        ▼   for every key in the template:
  speaks the key ──► listens ──► parses value by type ──► next key
        │
        ▼
  filled JSON record (editable) ──► Download
```

## Contents

- [Quick start](#quick-start)
- [Templates](#templates)
- [Using the voice session](#using-the-voice-session)
- [Response timeout and defaults](#response-timeout-and-defaults)
- [Configuration](#configuration)
- [HTTP API](#http-api)
- [Browser support](#browser-support)
- [Testing and troubleshooting](#testing-and-troubleshooting)
- [Security notes](#security-notes)
- [Project layout](#project-layout)
- [Limitations](#limitations)

## Quick start

Requirements: Go 1.22 or newer, and Google Chrome (or Edge/Safari) for voice input.

```bash
cd voiceservice
go mod tidy        # downloads Gin and writes go.sum
go run .           # listens on http://localhost:8080
```

Open <http://localhost:8080/create?template=patient> and press **Start voice session**. The browser will ask for microphone permission the first time.

## Templates

A template is a JSON object of `key: value` pairs. The **value in the template defines the type** of the answer. The actual value is only an example and is never used as a default.

```json
{
  "full_name": "John Doe",
  "age": 42,
  "weight_kg": 72.5,
  "smoker": false,
  "allergies": ["penicillin", "peanuts"],
  "visit_scores": [7, 8, 9],
  "address": { "city": "Ithaca", "zip": "14853" },
  "notes": "free text"
}
```

| Template value | Type | What the user says |
|---|---|---|
| `"text"` or `null` | string | Any phrase |
| `42` | int | A whole number: "42" or "forty two" |
| `72.5` | float | A number: "72.5", "seventy two point five" |
| `true` / `false` | bool | "yes" or "no" (also yeah, yep, true, false, nope, ...) |
| `[1, 2, 3]` | list of int | Items one at a time, then "done" |
| `["a", "b"]` | list of string | Items one at a time, then "done" |
| `{ ... }` | nested object | Each inner key is asked separately, as `address, city` |

How types are decided:

- Numbers are int unless they contain `.`, `e` or `E` (`1.0` is a float, `1` is an int).
- A list takes its element type from all of its items. Mixed int and float give float. Any other mix gives string. An empty list is a list of string.
- Nested objects are flattened for asking and **rebuilt in the same shape** in the output.
- The key order of your template is preserved.

### Passing a template

`/create?template=` accepts either:

1. **A template name.** `?template=patient` loads `templates/patient.json`. Put your own `.json` files in the `templates/` directory. The `.json` suffix is optional. Names may not contain path separators and may not start with a dot.
2. **Inline JSON.** URL-encode it:

   ```
   /create?template=%7B%22name%22%3A%22%22%2C%22age%22%3A0%7D
   ```

   On the command line, `curl -G --data-urlencode 'template={"name":"","age":0}' http://localhost:8080/create` does the encoding for you.

The landing page at `/` lists saved templates and has a box where you can paste JSON.

### Example output

```json
{
  "full_name": "Jane Roe",
  "age": 42,
  "weight_kg": 72.5,
  "smoker": false,
  "allergies": [
    "penicillin",
    "peanuts"
  ],
  "visit_scores": [
    7,
    8,
    9
  ],
  "address": {
    "city": "Boston",
    "zip": "02108"
  },
  "notes": "follow up in two weeks"
}
```

Floats keep their decimal form, so a float answered with `0` is written as `0.0`.

## Using the voice session

1. Click **Start voice session**. The page reads each key and the expected type, then listens.
2. When a value is recognised, the page repeats it ("Got it: 42") and moves to the next key.
3. At the end, the filled JSON appears in a text box. **You can edit it** before clicking **Download JSON**. **Copy** and **Start over** are also available.

Voice commands:

| Say | Effect |
|---|---|
| `skip` | Leaves the current key as `null` and moves on. In a list, skips the whole list. |
| `repeat` | Asks the current key again. In a list, reads back the items so far. |
| `done` | Ends a list (also: finished, no more, that's all, stop). |

Other behaviour:

- If an answer can't be parsed for the expected type, for example a word where a whole number is expected, the page explains what it expects and asks again.
- Anything you can say you can also **type** in the "…or type an answer" box. This is useful without a microphone, and it is the automatic fallback if voice input becomes unavailable.
- The **Stop** button (the Start button while a session runs) ends the session at any time.
- Voice recognition is **English**. The language field in `create.html` defaults to `en-US`. Variants such as `en-GB` can change accent handling. Number-word parsing ("forty two") is English only.

## Response timeout and defaults

You decide how long the page waits for an answer after each prompt:

| Setting | Behaviour |
|---|---|
| `0` (default) | Wait **indefinitely**. A field only stays empty if the user says `skip`. |
| `N` seconds | Wait up to N seconds. If nothing is said, the field receives a **default value** and the session moves on. |

Defaults used when the wait runs out:

| Type | Default |
|---|---|
| int | `0` |
| float | `0.0` |
| bool | `false` |
| string | `""` |
| list | `[]` (or the items collected so far, because the timeout ends the list) |

`skip` and timeout are different on purpose: `skip` gives `null` and timeout gives the default, so you can tell "deliberately skipped" from "no response" in the data. The event log and the server record the reason for every answer.

Ways to set the timeout, in priority order:

1. URL parameter: `/create?template=patient&timeout=60`
2. Environment variable: `RESPONSE_TIMEOUT=60 go run .`
3. The "Wait for answer" box on the page. It is pre-filled from the first two and can be changed between fields.

Values are clamped to 0 to 3600 seconds. Silence does not count as a failure: the page keeps listening until the timeout expires. The timer restarts after every prompt, including re-prompts after an unparseable answer.

## Configuration
Please follow [FOXDEN configuration](https://chesscomputing.github.io/FOXDEN/docs/configuration.html),
the appropriate section should looks like:

```
VoiceTemplateService:
  RecordsDir: /path/records
  TemplatesDir: /path/templates
  ResponseTimeout: 30
  WebServer:
    Name: foxden-voice-template-service
    Port: 8087
    Verbose: 0
    LogFile: /Users/vk/Work/CHESS/FOXDEN/logs/VoiceTemplateService.log
    LogLongFile: true
    GinOptions:
      DisableConsoleColor: true
```

Browsers only allow microphone access on `https://` pages or on `http://localhost`. To use the service from another machine, serve it over HTTPS, either with `CERT_FILE`/`KEY_FILE` or behind a reverse proxy that terminates TLS.

## HTTP API

| Method | Path | Description |
|---|---|---|
| GET | `/` | Landing page: saved templates and a paste box |
| GET | `/create?template=…[&timeout=…]` | The voice UI. `400` with an error message if the template is missing or invalid |
| GET | `/api/template?template=…` | The parsed field list and the original template as JSON |
| POST | `/api/sessions/:id/answers` | Reports one answer (sent by the page after each field) |
| POST | `/api/sessions/:id/record` | Reports the finished record, as the exact JSON text |
| GET | `/api/sessions/:id` | Everything collected for a session so far |
| GET | `/healthz` | `{"status":"ok"}` |

`GET /api/template?template=patient` returns the following (shortened):

```json
{
  "fields": [
    { "path": ["full_name"], "type": "string" },
    { "path": ["age"], "type": "int" },
    { "path": ["allergies"], "type": "list", "elemType": "string" },
    { "path": ["address", "city"], "type": "string" }
  ],
  "template": { "full_name": "John Doe", "age": 42, "...": "..." }
}
```

Answer body (`POST /api/sessions/:id/answers`):

```json
{
  "index": 1,
  "field": "age",
  "type": "int",
  "heard": "forty two",
  "value": 42,
  "reason": "voice"
}
```

`reason` is one of `voice`, `typed`, `skip`, `timeout` or `done` (list finished normally). The server adds a timestamp and prints a line like:

```
[session 3f2a91bc] answer #2 field="age" type=int reason=voice heard="forty two" value="42"
```

Session IDs are generated by the page and must be 8 to 64 characters of letters, digits or hyphens.

## Browser support

**Speech recognition is performed by the browser**, not by this service. Chrome and Edge send audio to their vendor's cloud speech service, so they need internet access to it. The Go server never receives audio. It only receives the parsed answers listed above.

| Browser | Voice input | Notes |
|---|---|---|
| Chrome (desktop and Android) | Yes | Official Google Chrome with internet access to Google's speech service |
| Edge | Yes | Uses Microsoft's speech service |
| Safari (macOS, iOS) | Yes | Dictation/Siri must be enabled in system settings |
| Firefox | No | Keys are read aloud; answers can be typed |
| Brave, plain Chromium | No | Speech recognition is blocked or has no service keys, which causes `network` errors |

Reading keys aloud uses the browser's speech synthesis, which is widely available.

## Testing and troubleshooting

The voice card contains an **event log** that shows each step: what was spoken, the raw text heard, how it was parsed, and the server's response. The session ID is shown next to it.

**Test without a microphone:** type answers into the "…or type an answer" box. They follow exactly the same path as voice answers.

**Test the server API directly:**

```bash
curl -X POST localhost:8080/api/sessions/test-1234-abcd/answers \
  -H 'Content-Type: application/json' \
  -d '{"index":0,"field":"age","type":"int","heard":"forty two","value":42,"reason":"voice"}'

curl localhost:8080/api/sessions/test-1234-abcd
```

Common problems:

| Event log shows | Meaning and fix |
|---|---|
| `speech recognition: NOT available` | Unsupported browser. Use Chrome, Edge or Safari. |
| `recognition event: not-allowed` | Microphone blocked. Allow it for the site. It requires HTTPS or `localhost`. |
| `recognition event: network` | The browser can't reach its speech service. Check VPN, firewall, proxy and privacy extensions, or use official Chrome. After 3 consecutive errors the page switches to typed answers for that session ("Start over" retries voice). |
| `recognition event: audio-capture` | No usable microphone was found. |
| `heard …` followed by `could not parse … asking again` | The mic works but the text did not match the expected type. |
| Nothing after `speak: …` | No speech was detected. Check the system input device. |

## Security notes

- The session and record endpoints are **unauthenticated** and keep data in memory (capped at 1000 sessions, 1000 answers per session, 64 KB per answer, 256 KB per record). They are meant for testing and monitoring. Add authentication before exposing the service beyond a trusted network.
- Template names are validated so they cannot escape `TemplatesDir` FOXDEN configuration. Inline templates are rendered through Go's `html/template`, which escapes them.
- Finished records are written to disk only when `RecordsDir` FOXDEN configuratin is set, with `0600` file permissions.
- Voice data goes to the browser vendor's speech service (Chrome, Edge, Safari). Do not use voice input for data that may not leave your environment. For that you would need a self-hosted speech-to-text component, which this project does not include.

## Limitations

- Arrays of objects (for example `[{"a": 1}]`) are treated as lists of text, and an empty nested object produces no fields.
- Number-word parsing supports English only, up to millions. Spoken digits work in any language the browser recognises.
- Answers are final once spoken. To correct one, edit the JSON in the result box before downloading.
- Session data is in memory and is lost when the server restarts, except for records saved with `RecordsDir`.
