# Codex agent photo capture

`codex-agent-photos.jsonl` comes from a synthetic Codex CLI 0.180.0 probe. The probe made two PNGs and passed each
`tools.view_image` result to `image(result.image_url)` in one `functions.exec` call. The fixture keeps the call, both
completed `ImageView` events and the provider output. Identifiers, times, paths and tool text use made-up values.

Each `ImageView` carries a path. The corresponding `response_item` of type `custom_tool_call_output` carries both PNGs as
base64 data URLs in ordered `input_image` parts. Chat serves those bytes through the photo endpoint for that session,
conversation, entry and index. A reference by itself stays a label. The probe establishes this output form for
forwarded images. It includes two images of different dimensions so the regression can check their order after reload.

Agent tool photos accept PNG, JPEG and GIF with bounded encoded bytes and raster dimensions. A tool output can show up to
four photos of up to 5 MiB each. Pagination and photo lookup use the same 32 MiB Codex record limit, including JSON and
base64 overhead. Chat displays its skipped-entry notice for a record beyond that limit. Within the record limit, an
unavailable image leaves the other photos usable.
