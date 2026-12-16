---
name: hearth-walkthrough-video
description: Make a narrated walkthrough video of Hearth changes (a PR or stack of PRs) from real screens, live data, and a Kokoro voice-over. Use when asked for a video, demo, or walkthrough of Hearth work.
---

# Hearth walkthrough video

A walkthrough shows one reviewer what changed, what it looks like, and what still needs fixing. It's built with the `fframes-video` skill. Load that skill first and follow its loop. This skill adds Hearth's structure, vocabulary, and look.

## Workflow

1. **Capture real data.** Run the changed branch with the [verify-hearth](../verify-hearth/SKILL.md) skill on simulated Devices. Seed realistic Automations through the `/v1` API, drive the dashboard, and capture 1920×1080 screenshots. Phones are 390×844. Send a few live Hearth turns when the change involves the Agent. Write `manifest.md` (file, what it shows, exact visible text) and `facts.md`: prompts, verbatim replies, tool arguments from conversation history, latencies, and every rough edge. Done when every narrated claim has a screenshot or a `facts.md` line behind it.
2. **Write the script** as one narration paragraph per scene. Use the real names, numbers, and tool calls from `facts.md`.
3. **Voice.** Make one WAV per scene with Kokoro voice `af_heart` at speed 1.0. Write PR numbers as spoken ("six-thirteen"). Scene duration is the WAV length plus 0.5 s lead-in and about 0.9 s tail.
4. **Build, check, and render** with fframes. Every callout must sit on the exact UI element: crop the PNG to find coordinates, and confirm with a full-size `frame`.

## Structure

| Scene | Job |
|---|---|
| **Cold open** | One real Automation drawn as Hearth flow cards, plus a person's one-line request. The stakes in about 12 s. |
| **Problem** | What happened before the change, shown, not told: e.g. a whole JSON definition streaming in to replace every card. |
| **Chapter** (one per PR) | A real screen per beat. Narrate the *why*, then show the result with a callout. |
| **Findings** | One card per live-test problem: severity tag, title, screenshot crop, and the PR that should fix it. |
| **Decisions** | Decisions worth changing as cards; decisions worth keeping as one muted row. |
| **Outro** | The opening scenario, now saved, plus the merge order. |

Aim for about 3.5–4 minutes for a five-PR stack.

## Vocabulary

- **Window**: a screenshot in a rounded, shadowed frame (radius 26) that springs in. The camera then zooms toward the region being narrated.
- **Callout**: a rounded outline (radius 16, 4 px stroke) drawn on with `stroke-dashoffset`. It lands on the word that names the element.
- **Label chip**: a short pill at top-right naming what the callout marks ("Message · Added").
- **Chapter chip**: a pill at top-left, `PR #613 · Change operations`, present for the whole chapter.
- **Progress rail**: one segment per PR along the bottom, labelled with its number. Each fills as its chapter plays and is carried across every cut.
- **Flow card**: Hearth's step card (icon tile, small kind label, large detail). Use these to redraw real Automations in diagram scenes.
- **Phone pair**: Chat and Editor phones side by side with their tab names underneath.
- **Push**: the transition between related screens (±125 px). Other cuts cross-fade over 0.3 s.

## Look

- Background `#07070a`, with a faint drifting dot grid (48 px pitch) like Hearth's canvas.
- Purple `#a77bff` for chapter and rail, light purple `#c4a8ff` for chip text, orange `#ff8a3d` for accept and severity HIGH, green `#65dfa1` for Added, white `#fafafa`, muted `#aaaab5`. These are sampled from the dashboard; resample if its theme changes.
- DM Sans Medium for all text. Use a monospace face (Liberation Mono) only for tool names and operations.
- Easing: ease-in-out (1 s) for camera moves; a spring (stiffness 160, damping 20) for entrances; 0.3–0.36 s fades. Each screen keeps a slow 3–4 % drift so a hold never freezes.

## Voice

- Speak as a confident colleague explaining to the reviewer: plain verbs, short sentences, one idea per sentence.
- Every PR chapter opens "Pull request six-thirteen…" and says what it does for a person before how.
- Quote real evidence: the actual tool call, "that turn took three point three seconds", "not one full rewrite".
- Findings name their severity, the observed behavior, and the PR that owns the fix.
- On-screen text is a key phrase of at most 8 words. The voice carries the explanation.

Hearth's walkthrough of PRs #613–#617 is the reference: `/home/michael/code/hearth-walkthrough/video/src/lib.rs` (components `window`, `outline`, `chip`, `node`, `phones`, `findings`), with captures in `../captures/`, when that folder exists on this machine.