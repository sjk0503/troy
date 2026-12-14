// Package web is the local HTTP server behind `troy ui`: it serves the web app embedded in the
// binary and the JSON API the app talks to, as docs/HTTP-API.md describes it.
//
// The server exists for one person on one machine, and everything in it follows from that:
//
//   - It listens on 127.0.0.1 only and answers only requests whose Host header names a loopback
//     host, which stops DNS rebinding.
//   - Every `/api/` request needs Authorization: Bearer with a secret the server knows. `troy ui`
//     opens an address with a sign-in code that works once and expires; the server trades it
//     for a secret of that browser's own, handed over in the address fragment (/#s=<secret>),
//     which the app keeps in localStorage once the server has accepted a request made with
//     it. The command line uses the secret of the run from the state file. No cookie is set
//     or read: a browser sends the cookies of 127.0.0.1 to every server there, whatever its
//     port.
//   - Writes also need the header `X-Troy: 1`, and a request that names another origin is
//     refused. Preflights are refused, and no answer carries a CORS header.
//   - No endpoint takes a file path from the client and writes to it.
//
// In remote mode (Options.Upstream) the endpoints of the data are forwarded to a Troy server,
// which adds nothing to what a browser may hold: the owner key is added by the Upstream, on
// this side (forward.go). troy serve answers them with NewAPI (api.go), the endpoints of the
// data alone, behind its own key check. The running app switches between the database and a
// Troy server without a restart (App.Use), and GET and PUT /api/mode show and change where the
// records are kept, with the work done by the command line (mode.go).
//
// The files, by what they hold: web.go (Run and its options), server.go (the checks every
// request passes and the routes), api_*.go (the endpoints), dto.go (the JSON shapes, mapped
// from core in one place), headline.go (the short label of a record), events.go (the event
// stream), static.go (the app's files), state.go (the state file and Running), open.go (opening
// the browser), forward.go (remote mode), api.go (the API for troy serve).
package web
