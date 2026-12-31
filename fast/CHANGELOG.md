# Changelog

## Unreleased

- `fixadapter`: FAST <-> `quickfix.Message` conversion.

- `fastdump` command for decoding hex captures; runnable godoc examples.

- Session resets: template `reset="yes"`, `Decoder.PeekTemplate`, `Channel.ResetOn`.
- Typed `*fast.Error` with template, field path and byte offset.
- `Accessor` for pre-resolved typed field reads.
- Streaming: `DecodeAll`, `Channel` with sequence gap detection.
- Low-allocation decoder, benchmarks, fuzz targets and CI workflow.
- Template id inference and `Lenient` decoding for mid-stream captures.
- Encoder with round-trip tests.
- All FAST 1.1 operators and dictionary scopes; decoder verified against
  Millennium Exchange 7.10 captures.
