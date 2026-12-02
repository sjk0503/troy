// Package web is the local HTTP server behind `troy ui`: it serves the web app embedded in the
// binary and the JSON API the app talks to, as docs/HTTP-API.md describes it.
//
// The server exists for one person on one machine, and everything in it follows from that:
//
//   - It listens on 127.0.0.1 only and answers only requests whose Host header names a loopback
//     host, which stops DNS rebinding.
//   - A random token made at start is the only way in. `troy ui` opens the address that carries
//     it, the server trades it for a session cookie, and every `/api/` request needs the cookie.
//   - Writes also need the header `X-Troy: 1`, and a request that names another origin is
//     refused. Preflights are refused, and no answer carries a CORS header.
//   - No endpoint takes a file path from the client and writes to it.
//
// The files, by what they hold: web.go (Run and its options), server.go (the checks every
// request passes and the routes), api_*.go (the endpoints), dto.go (the JSON shapes, mapped
// from core in one place), headline.go (the short label of a record), events.go (the event
// stream), static.go (the app's files), state.go (the state file and Running), open.go (opening
// the browser).
package web
