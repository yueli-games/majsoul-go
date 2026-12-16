// Package majsoul is an unofficial Mahjong Soul client for the
// international Chinese WebGL service.
//
// Use [Probe] to verify the public route without signing in. [Login] opens a
// single account session. A login may disconnect another device. End active
// games before you sign in. No operation reconnects or retries a login.
//
// A [Client] supports concurrent callers. Requests share one ordered socket.
// Use context deadlines and always close the client. Queries ask the server
// for fresh data. Account storage, scheduling and data caching belong to the
// caller. [Client.Queries] provides typed services. [Client.Actions] only
// grants the write operations named by the caller and does not send a request.
//
// Query the [github.com/yueli-games/majsoul-go/catalog] package for the
// verification status of an RPC. For example, catalog.Lookup(catalog.FetchDailyTask)
// describes the method behind [Client.DailyTasks].
package majsoul
