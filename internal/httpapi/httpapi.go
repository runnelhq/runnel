// Package httpapi sends the requests of the blocks that talk to an HTTP API (Q-HTTPKern):
// the action http.request, the transforms http.input and http.lookup, and the test of a
// connection.
//
//   - connection.go: a connection of type http or m365 with base address, headers and
//     sign-in, and the address of a request (API)
//   - call.go: requests with timeout, size limit and repeats after Retry-After (Call)
//   - pace.go: requests per second and waits shared by several calls (Pace)
//   - body.go: the body of a request, and the answer read into a value
//   - check.go: test of a connection
//
// Query, headers and body of requests and answers are never part of messages or logs,
// since they may hold keys; only an error answer is quoted by its beginning (Excerpt).
package httpapi
