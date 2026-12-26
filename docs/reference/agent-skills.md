# Agent skills and provider continuation

The household agent exposes the bundled `hearth-automations` instructions
through its `skill` tool. The model decides when to load it; it is guidance, not
a write-authorization gate. It describes discovery, clarification, supported
Entity capabilities, trigger routing, validation recovery, and existing
Automations. Use `present_automation` for a new Automation or a substantial
rewrite. A turn with an open draft also offers `propose_automation_changes`.
It applies a short list of edits to the current draft, validates the
result through presentation, and returns an Automation Change Proposal in
`automation.presented` and history. Each successful proposal becomes the draft for
the next call in that turn. Failed calls leave the draft unchanged. The base
hash identifies the definition each call started from. Optional `focus` targets identify the
person's selection. Only the docked Hearth panel sends the Automation draft
and focus with a message. In full-page conversations, suggestions stay in
the conversation until the person chooses **Review and save** (or **Open** for
an existing Automation). This opens the Automation page with a whole proposal
as an unsaved draft or suggested changes applied as one undoable edit per
suggestion. A replacement targets the Automation ID;
the draft keeps its own saved revision for Save. If any operation fails, the
card explains why and none of the edits apply. A saved reference opens the current Automation.

After a successful edit, Hearth says “I've added that to your draft — save
when it looks right.” Each suggestion is undoable in one step. For a new
Automation, Hearth says “I've drafted it — it starts paused; save to keep it.”
If the person explicitly requests automatic running, Hearth describes that
setting instead. A replacement opens as a whole draft to save when it looks
right. A reference shows the saved Automation.

The Agent cannot call `create_automation` or `replace_automation`; its tool
inventory excludes them. Only an explicit browser Save persists a draft. A model
turn is not permission to save a draft or run a newly drafted Automation. See
[dashboard draft and save behavior](dashboards.md).

## Provider connection

The default `openai` provider uses OpenAI's Responses API. `agent.base_url`, when configured, must
name a compatible API root (for example, `https://api.openai.com/v1`), not a
Chat Completions endpoint. Reasoning and function tools are sent together through
`/responses`. Configure the model and reasoning explicitly for the intended
provider; [Core agent configuration](../../blood/hearthd/src/agent_settings.blood) owns defaults.

Hearth retains the full provider output items, including encrypted reasoning,
in private conversation metadata and sends them back with tool results. This
supports continuation after a restart without provider-side conversation storage
or `previous_response_id`. The public history and SSE payloads expose text and
tool activity. Hearth retries a request once after a connection failure or a
408, 409, 429, or 5xx status, honoring `Retry-After` or `Retry-After-Ms` and
`x-should-retry`; server-requested delays above 120 seconds decline retry. This
happens before any response chunk streams, so no tool call is announced or run
twice. Malformed, truncated, token-limited, and other
failed provider responses are never retried and fail the turn before any
returned tool calls execute.

Start a new conversation after migrating from Chat Completions: old assistant
messages do not contain the required Responses continuation items.

### OpenCode Go

`agent.provider: opencode-go` selects a separate Chat Completions adapter.
Assembly reads only
`HEARTH_OPENCODE_GO_API_KEY`; it never falls back to the OpenAI credential.
The default API root is `https://opencode.ai/inference/go/openai/v1`.
An explicit `agent.base_url` must name a compatible Chat Completions API root.
Reasoning effort is omitted by default. Explicit supported values for the initial
DeepSeek target are `low`, `high`, and `max`, not OpenAI's `none` or `medium`.

Hearth sends `User-Agent: hearth/1.0` and a request-scoped `X-Opencode-Session`
equal to the canonical conversation ID. Concurrent conversations never share a
mutable session header. The adapter retains `reasoning_content` alongside native
tool calls for every assistant response, including final replies, and restores it
after a database reopen. Reasoning never enters public history or SSE payloads.
It uses the same single transient-status retry. Failed, truncated, malformed,
and token-limited responses are not retried and fail before their tool calls
execute. The complete
assistant batch still commits before any tool runs.

The first user message privately pins its provider outside the recent-history
budget. Missing legacy metadata means OpenAI. Switching provider requires a new
conversation; the rejected turn does not append history or contact a model.
Reading old conversations and their view artifacts remains supported. Changing a
model within one provider is not a guarantee of continuation compatibility.

OpenCode's [Go guide](https://opencode.ai/v2/docs/console/go#where-can-i-use-it)
describes coding-agent traffic as the intended use. Household-assistant
eligibility remains unconfirmed. Do not disguise Hearth as another client.
The [public catalog](https://opencode.ai/inference/go/v1/models) advertised the
selected model's Chat Completions API, tool support, and `reasoning_content`
field when this integration was developed. Deterministic protocol and restart
tests are synthetic; they do not establish household-use eligibility or
physical-device behavior.

### Fireworks

`agent.provider: fireworks` uses the OpenCode Go Chat Completions adapter
against Fireworks Serverless. Assembly reads only `HEARTH_FIREWORKS_API_KEY`.
The default API root is `https://api.fireworks.ai/inference/v1` and the default
model is the Ultra-fast DeepSeek V4.1 Flash route,
`accounts/fireworks/routers/deepseek-v4p1-flash-1017-ultrafast`. Reasoning
effort is omitted by default; explicit values are `none`, `low`, `high`, and
`max`. Hearth sends the conversation ID as `X-Session-Affinity`, which routes a
conversation's requests to the replica that holds its prompt cache. Retention
of `reasoning_content`, retries, and failure handling match OpenCode Go.
Fireworks conversations pin the `fireworks` provider, so switching to or from
OpenCode Go requires a new conversation.

## Starter questions

Core generates the starter questions an empty conversation offers. A scheduler
in Core assembly runs the first pass two minutes after startup, then one pass
per `agent.starter_questions.refresh_interval` (default `1h`, minimum `5m`),
measured from the end of the previous pass. Each pass has a 90-second deadline.
Set `agent.starter_questions.enabled: false`, `--agent-starter-questions=false`,
or `HEARTHD_AGENT_STARTER_QUESTIONS=false` to turn generation off.

Each pass sends a household digest to the configured provider and model without
a user request. The model call has no tools. Per-section caps and a 16 KiB total
limit bound the digest; the limit drops the last lines first. It contains:

- the local time and the household unit system
- offline Devices: Devices of any kind but `sensor` whose enabled Entities
  with known availability are all unavailable. A reachable Device with one
  available Entity, or a sensor, button, or remote that is quiet between uses,
  is not listed.
- current State in household units for locks, covers, binary sensors,
  thermostats, temperature, humidity, and media players, labeled with plain
  type words rather than type IDs and with the Entity's effective Area
- counts of each enabled Entity type with known availability
- Automation failures, interruptions, and unknown-condition skips from the last
  24 hours
- up to eight previews, from the most recently active conversations that have one
- the previous starter questions

Tapping a starter question sends its prompt immediately, so Core guards against
questions that request a Command. The instruction forbids device changes, and
Core drops any question whose title or prompt starts with a command verb such as
"turn", "unlock", or "set". A reply needs at least three valid questions, and
Core keeps the first four. Any failure keeps the previous questions.

`GET /v1/agent/starter-questions` serves the in-memory questions and `enabled`.
It returns an empty list and a null `generated_at` until the first successful
pass after startup, and always when generation is off.

`POST /v1/agent/starter-questions/refresh` runs a pass now and returns the same
body. If a pass is already running, scheduled or manual, the request waits for
that pass instead of starting another model call. It returns 503 when generation
is off, admission is closed, or the pass is canceled; 500 for a digest or
conversation read failure; and 502 when the model call fails, times out, or
yields fewer than three valid questions. Completing a refresh, scheduled or
manual, schedules the next pass one refresh interval later.

The browser reads the questions when the dashboard loads and offers no questions
until that read answers. It chooses once when an empty conversation appears and
keeps that choice until the conversation has its first message. It shows the
fixed questions when the list is empty or the read fails. While Core generates
questions, **Suggest other questions** under the chips calls the refresh route
and replaces the chips with the new ones. A failure keeps the current chips.
See [starter question generation](../../blood/hearthd/src/core/agent/starter_questions.blood)
and the [digest reader](../../blood/hearthd/src/core/agent/household_digest.blood).

## Configuration compatibility

The removed `agent.max_steps` key is rejected, including when set to zero or null.
Use `agent.max_iterations`, `--agent-max-iterations`, or
`HEARTHD_AGENT_MAX_ITERATIONS`. This limit counts model-generation cycles, not
the former graph steps; the values are not interchangeable.

## Questions

The agent asks a Question through its always-visible `ask_user` tool, with a
`question`, two to six `options` (`id`, `label`, optional `description`), and
optional `multiple`. Core rejects invalid arguments as a modeled tool failure,
and the model can call again. A valid call ends the turn when its result commits, without another model call
and without storing a closing assistant message. The stored turn ends with the
`ask_user` call and its tool result, and `turn.finished` carries an empty reply.
Text the model writes alongside the call is not shown. Remaining calls in the
same batch do not run; the tool description tells the model to ask before
calling Command tools.

A pick is an ordinary message whose `text` is the chosen labels and whose
`answer` is `{"call_id":…,"selected":[…option ids]}`. While the turn holds the
conversation, Core accepts the answer only if `call_id` names an `ask_user` call
Core accepted in the latest reply, and `selected` holds known ids: exactly one
unless `multiple` is set. Otherwise the turn fails before saving the message, with "this question is no
longer open" or "invalid question answer": a 400 reply on the blocking route or
a `turn.failed` event on SSE. History returns `answer` on the stored user
message.

The dashboard shows each accepted call as a Question card instead of tool
activity. The first user message after it decides the card: a pick for that call
answers it, and any other message passes it over. Only the latest reply's
Question accepts picks, and only while the composer could send. A decided card
folds to its question and outcome; its options open on request.

## Turn lifetime

Core owns each turn, not the request that started it. A turn keeps the caller's
values but not its cancellation: when the browser disconnects, the turn keeps
running and only the events stop. It ends with its final reply, a failure, its
`agent.turn_timeout` deadline (default `5m`, minimum `30s`), or Drain at
shutdown. The deadline starts at admission, so time spent waiting behind another
turn in the same conversation counts against it. A waiting turn keeps waiting
after its caller leaves and runs when the conversation is free. It persists its
message only when it starts; a waiting turn that expires or is canceled appends
nothing.

`GET /v1/agent/conversations/{id}/messages` reports the latest turn in `turn`:
`{"state":"running","started_at":…}` while it runs, and
`{"state":"failed","started_at":…,"error":…,"prompt":…}` after it ends without a
reply. `prompt` is the failed turn's own message, which it may have failed
before saving.
`turn` is absent once the turn finished, when a Drain cancellation ended it, and
after Core restarts, because the state is held in memory. While another turn
waits for the conversation, `turn` stays running until that turn replaces it. A
turn for an unknown conversation records no state. Saved rows appear as the turn
runs, so history also shows its progress.

The dashboard follows a turn it is not streaming. When a stream ends without
`turn.finished` or `turn.failed`, or a conversation opens while its turn runs,
the page stays busy and re-reads history every two seconds, and immediately when
the page becomes visible, until `turn` is no longer running. A failed turn
offers its own prompt again. When the page sent the dropped turn and history never
recorded its prompt, the turn did not start, and the page offers that prompt
again even if an older turn's failure is still reported. A client error such as
404 stops following and asks the person to reload history.

## Public turn failures

Blocking HTTP turns return 502 for a provider call failure, an empty model
response, or another failure after the turn actor starts, 503 when admission is
unavailable or for Drain cancellation, 504 when the turn outlives its deadline,
and a safe internal 500 for an admission or setup fault. Admission accepts at
most 128 active and queued turns in total; an otherwise valid send at capacity
returns 503 before the message is persisted or SSE headers are sent. A provider
timeout inside the turn deadline remains a model failure. A caller that
disconnects stops receiving the blocking response; the turn keeps running in
Core.

The SSE message route is handled outside the OpenAPI operation table. It streams
the same turn as the blocking route. After headers commit, unexpected failure
ends with opaque `turn.failed` text rather than a new HTTP status. A deadline
ends with "agent turn timed out", and Drain cancellation with its cancellation
message.
Modeled tool failures remain recoverable tool observations; trace persistence
and other turn-fatal faults remain private and do not become public history or
SSE text. See the
[Agent HTTP boundary](../../blood/hearthd/src/agent_routes.blood) and
[stream framing](../../blood/hearthd/src/api/agent_stream.blood).
