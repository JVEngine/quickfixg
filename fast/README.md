# fast

A FAST 1.1 (FIX Adapted for STreaming) codec for Go, driven by standard FAST
template XML. Verified against real Millennium Exchange 7.10 captures.

```go
import "github.com/JVEngine/quickfixg/fast"
```

## Features

- Stop-bit primitives, presence maps, nullable values.
- All field types and operators: constant, default, copy, increment, delta
  (integer, string, bytes, decimal), tail, decimal exponent/mantissa operators.
- Dictionary scopes: global, template, type and user-defined.
- Groups, sequences, static `templateRef`, optional groups and sequences.
- Decoder and encoder with round-trip tests across all templates.
- Low-allocation decoding (string interning, pooled group/sequence storage).
- Template id inference for mid-stream captures (`InferTemplate`, `Lenient`).
- Streaming helpers: `DecodeAll` for packed messages, `Channel` for sequence
  gap detection and session resets.
- Pre-resolved field access (`Accessor`) and typed `*fast.Error`.

## Decode

```go
f, _ := os.Open("templates.xml")
tpls, err := fast.ParseTemplates(f)

dec := fast.NewDecoder(tpls)
var msg fast.Message
n, err := dec.Decode(buf, &msg) // n bytes consumed
fmt.Println(msg.Template, msg.TemplateID)
seq, _ := msg.Get("ApplSeqNum")
```

A `Message` is reused across calls; its contents are valid only until the next
`Decode` into it. Copy anything you need to keep.

Typed access without a name lookup per message:

```go
seqNum, _ := dec.Accessor(20, "ApplSeqNum")
fmt.Println(seqNum.Uint(&msg))
```

## Encode

```go
enc := fast.NewEncoder(tpls)
out, err := enc.Encode(nil, &fast.Message{
    TemplateID: 3,
    Fields:     []fast.Value{{Name: "ApplSeqNum", Kind: fast.Uint32, U: 1}},
})
```

Fields are matched by name; missing fields are null.

## Streams

```go
// Several messages packed in one buffer.
dec.DecodeAll(packet, &msg, func(m *fast.Message) error { return nil })

// Gap detection and session handling per channel.
ch := fast.NewChannel(tpls)
ch.OnGap = func(g fast.Gap) { log.Printf("missed %d", g.Missing()) }
ch.ResetOn = map[uint32]bool{1: true} // Logon starts a new session
err := ch.Handle(packet, &msg)
```

Dictionary resets happen in three ways: `Decoder.Reset`/`Encoder.Reset` (also
clears the remembered template id), `reset="yes"` on a template (dictionaries
are cleared before that message), and `Channel.ResetOn`.

## Mid-stream captures

A capture that starts after the session began has no template id and lacks
copy state. Set `dec.Lenient = true` and call
`dec.InferTemplate(samples)` to pick the template that decodes the samples
best.

## FIX adapter

`fast/fixadapter` converts between FAST messages and `quickfix.Message` using
the template field ids as FIX tags:

```go
fm, err := fixadapter.ToFIX(tpls, &msg)             // decoded FAST -> FIX
back, err := fixadapter.FromFIX(tpls, 20, fm)       // FIX -> FAST, then enc.Encode
```

Sequences become repeating groups (count tag = the `<length>` id), groups are
flattened, and decimals are formatted without exponent notation. Fields
without an id are skipped. Nested sequences inside entries are not handled.

## fastdump

`go run ./fast/cmd/fastdump -t templates.xml [-lenient] [file]` decodes hex
messages, one per line (optionally `channel hex`; each channel keeps its own
decoder state), and prints the fields. It exits non-zero if any message fails.

## Errors

Failures are `*fast.Error` with `Template`, `TemplateID`, `Path` (field names
from the root) and `Offset`. `errors.Is` still reaches causes such as
`ops.ErrMissingValue` and `fast.ErrUnknownTemplate`.

## Limitations

- Dynamic `templateRef` (a template named in the data) is not supported; no
  Millennium template uses it, so there is nothing to verify it against.
- The `tail` operator applies to strings and byte vectors only, as in the
  FAST 1.1 spec; when encoding it cannot shrink a string.
- Only four of the 33 Millennium templates are covered by real captures;
  the rest are tested with synthetic round trips.

## Testing

```
go vet ./fast/...
go test -race ./fast/...
go test ./fast -run xxx -bench Decode
go test ./fast -fuzz FuzzDecode -fuzztime 30s
```
