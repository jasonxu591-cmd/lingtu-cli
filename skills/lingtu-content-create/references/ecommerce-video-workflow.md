# Ecommerce Video Workflow

Use this workflow when the user asks for selling videos, UGC-style product videos, short product ads, target-market scripts, or multiple video variants.

## Inputs

Collect or infer:

- Product type and core selling points.
- Target market/country and language.
- Video count, duration, aspect ratio, resolution, and model.
- Whether subtitles, on-screen text, voiceover, product labels, or watermark are allowed.
- Available product reference images in the user-provided order; no fixed number or role set is required.

If the user asks for a current target market or audience and it could materially affect the script, check current marketplace/search context before writing prompts.

## Audience And Script Design

For each target market, convert the product into realistic use cases:

- Who buys it.
- Where it is used.
- What problem or mood it solves.
- What action proves the selling point in under 10 seconds.

For short ecommerce videos, avoid overloading the prompt. A simple single-scene video will usually contain:

- One product.
- One setting.
- One action.
- One short spoken line or voiceover if language is requested.

## Prompt Rules

- Keep prompts compact, especially for 10-second videos.
- For Wan (`wan3.0-video`), read `wan-prompt-guide.md` and choose a formula based on the supplied media and desired shot structure. Multi-shot requests may use numbered shots and timestamps.
- For other video models, use this field format and order: `Video style:`, `Scene:`, `Camera:`, `Tone & pacing:`, `Character:`, `Spoken script:`, `Audio:`, `Overall feeling:`.
- The eight-field restriction applies only to the other-model template; Wan may use its native formulas.
- Use the target-market language for dialogue or voiceover.
- If the user says no subtitles, explicitly include "No subtitles, no on-screen text."
- For realistic videos, specify handheld phone footage, real home/store lighting, authentic reaction, and no flashy effects.
- Avoid asking the model to show long product copy or exact text; video models often render text poorly.
- Preserve product identity using the supplied images and keep their order stable. Generate the video directly; do not add a reference-image optimization or generation stage.
- Read `videos.md`; choose model, duration, ratio and resolution from the live create catalogue. Do not assume a fixed model or 480p default.

## 10-Second Variant Pattern

Generate variants by changing scenario and buyer motivation, not by rewriting the same shot:

1. Bedroom or personal space transformation.
2. Couple, family, or gift use.
3. Desk, study, work, or daily routine.
4. Social proof or casual gathering.
5. Close product demo or key action.

## Prompt Template (Other Video Models)

```text
Video style:
10s vertical realistic iPhone-style handheld UGC video, 9:16, natural phone footage, no flashy effects.

Scene:
[Target market setting]. [Target user] uses one [product] to [single action / selling point]. [Visible realistic result].

Camera:
[Handheld phone camera behavior, framing, close-ups, movement, and what product details must stay visible.]

Tone & pacing:
[Authentic tone and pacing, usually quick hook, simple demo, natural reaction within 10 seconds.]

Character:
[Target user / creator description, outfit or lifestyle context, and how they interact with the product.]

Spoken script:
[Target-language spoken line or short voiceover. Keep it one sentence for 10-second videos.]

Audio:
[Natural room audio / casual voice / no music or subtle platform-native background music. Include subtitle/text restrictions here if needed.]

Overall feeling:
[The final impression: realistic, useful, everyday, trustworthy, not polished studio advertising.]
```

## Generation And Result Handling

Read `videos.md` for create submission, settlement, recovery and download commands. Default to one task; create multiple variants only when requested. Keep the original UUID/ref on timeout, pending or unknown outcomes. Download completed videos with a valid result.videoUrl within 24 hours of task creation, including when billing is held or under review. Only report a final charge after capture.

## Failure Handling

Unsupported models or specs stop submission; choose only catalogue-confirmed options within the user's request. Do not switch providers or create a replacement task after an uncertain outcome. Preserve the original ref for diagnosis.
