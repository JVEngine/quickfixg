# quickfixg
A Go port of the FIX engine from [iTasks/quickfixj](https://github.com/iTasks/quickfixj) (QuickFIX/J), built incrementally.

## Implemented (package `quickfix`)
- Message model, parser/serializer (BodyLength/CheckSum), stream framing, typed field and repeating-group helpers
- QuickFIX config parser (`[DEFAULT]`/`[SESSION]`)
- Data dictionaries: XML loader (components, groups) with embedded FIX 4.0–4.4, 5.0, 5.0SP1 specs;
  validation (required fields, enums, formats, groups, duplicates) with session-level Reject (373 reason codes)
- Session layer: logon, heartbeat, test request, resend/gap fill, sequence reset, logout, reject, queueing of out-of-order messages
- FIXT.1.1 validation routes session/admin messages through `TransportDataDictionary`
  and application messages through `AppDataDictionary` (one application dictionary per session)
- Message stores: memory, file journal
- Session schedules (StartTime/EndTime/TimeZone/Weekdays/StartDay/EndDay)
- TCP and TLS acceptor/initiator with reconnect (`SocketUseSSL`, `SocketCertFile`, `SocketKeyFile`, `SocketCAFile`, `NeedClientAuth`)

## FAST codec (package `fast`)
A FAST 1.1 decoder/encoder driven by template XML, verified against Millennium Exchange 7.10 captures: all operators and dictionary scopes, low-allocation decoding, streaming helpers, typed errors, session resets. See [fast/README.md](fast/README.md).

## Not yet ported from QuickFIX/J
Generated typed message classes (quickfixj-messages codegen / dictgenerator), SQL/JDBC store,
FIXT.1.1 `DefaultApplVerID` logon negotiation and per-message `ApplVerID` switching,
per-session acceptor ports,
JMX/metrics, proxy support, and the examples/perf/stress modules.

```
go test -race ./...
go run ./cmd/example -config session.cfg
```
