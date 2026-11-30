# quickfixg
A Go implementation of the FIX session layer modelled after QuickFIX/J.

Implemented (package `quickfix`): message model, parser/serializer with BodyLength/CheckSum,
stream framing, QuickFIX config parsing, memory and file message stores, session protocol
(logon, heartbeat, test request, resend request with gap fill, sequence reset, logout,
reject, out-of-order queueing), and TCP acceptor/initiator with reconnect.

Not yet implemented: data dictionary validation and generated typed messages, TLS,
schedules, JDBC-style stores, and per-session ports for acceptors (one listener, first acceptor session's address).

```
go test -race ./...
go run ./cmd/example -config session.cfg
```
