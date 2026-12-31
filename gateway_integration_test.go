package majsoul

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
	"google.golang.org/protobuf/proto"
)

// The TLS fixture receives synthetic requests through net.Pipe only.
type fakeGateway struct {
	t         *testing.T
	connector connector
	mu        sync.Mutex
	methods   []string
	public    map[string]int
}

type request struct {
	t      *testing.T
	ws     *websocket.Conn
	id     uint16
	method string
	body   []byte
}

func (r *request) send(header []byte, name string, data []byte) {
	b, err := proto.MarshalOptions{}.MarshalAppend(header, &wire.Wrapper{Name: name, Data: data})
	if err != nil {
		r.t.Errorf("encode response: %v", err)
		return
	}
	if err := r.ws.WriteMessage(websocket.BinaryMessage, b); err != nil {
		r.t.Errorf("write response: %v", err)
	}
}

func (r *request) reply(msg proto.Message) {
	data, err := proto.Marshal(msg)
	if err != nil {
		r.t.Errorf("encode body: %v", err)
		return
	}
	name := ""
	if r.id%2 == 0 {
		name = ".lq." + r.method
	}
	r.send(binary.LittleEndian.AppendUint16([]byte{3}, r.id), name, data)
}

func (r *request) push(name string, msg proto.Message) {
	data, err := proto.Marshal(msg)
	if err != nil {
		r.t.Errorf("encode notification: %v", err)
		return
	}
	r.send([]byte{1}, ".lq."+name, data)
}

func (g *fakeGateway) calls() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.methods)
}

func (g *fakeGateway) serveSocket(ws *websocket.Conn, script func(*request) bool) {
	defer ws.Close()
	for seq := uint16(1); ; seq++ {
		kind, b, err := ws.ReadMessage()
		if err != nil {
			return
		}
		if kind != websocket.BinaryMessage || len(b) < 3 || b[0] != 2 || binary.LittleEndian.Uint16(b[1:3]) != seq {
			g.t.Error("invalid request frame or sequence")
			return
		}
		var outer wire.Wrapper
		if err := proto.Unmarshal(b[3:], &outer); err != nil || !strings.HasPrefix(outer.Name, ".lq.") {
			g.t.Error("invalid request wrapper")
			return
		}
		req := &request{t: g.t, ws: ws, id: seq, method: strings.TrimPrefix(outer.Name, ".lq."), body: outer.Data}
		g.mu.Lock()
		g.methods = append(g.methods, req.method)
		g.mu.Unlock()
		if script != nil && script(req) {
			continue
		}
		switch req.method {
		case catalog.RequestConnection:
			var in wire.ReqRequestConnection
			if seq != 1 || proto.Unmarshal(req.body, &in) != nil || in.RouteId != "test-route" || in.Type != 1 || in.Platform != "Web" || in.Timestamp == 0 {
				g.t.Error("invalid route handshake")
				return
			}
			req.reply(&wire.ResRequestConnection{Result: 1})
		case catalog.Login:
			var in wire.ReqLogin
			h := hmac.New(sha256.New, []byte("lailai"))
			h.Write([]byte("offline"))
			if seq != 2 || proto.Unmarshal(req.body, &in) != nil || in.Account != "user@example.test" || in.Password != hex.EncodeToString(h.Sum(nil)) ||
				in.GetClientVersion().GetResource() != catalog.ResourceVersion || in.GetClientVersion().GetPackage() != catalog.PackageVersion ||
				in.ClientVersionString != "WebGL_2022-"+catalog.ResourceVersion || in.Tag != "cn" || len(in.Password) != 64 || len(in.RandomKey) != 36 || !in.Device.GetIsBrowser() {
				g.t.Error("invalid login request")
				return
			}
			if len(in.ProtoReflect().GetUnknown()) != 0 {
				g.t.Error("unexpected login fields")
				return
			}
			req.reply(&wire.ResLogin{AccountId: 42, Account: &wire.Account{AccountId: 42, Gold: proto.Uint32(120), Nickname: "fixture"}})
		default:
			g.t.Errorf("unexpected RPC %s", req.method)
			return
		}
	}
}

func simulate(t *testing.T, scenario string, script func(*request) bool) *fakeGateway {
	t.Helper()
	g := &fakeGateway{t: t, public: make(map[string]int)}
	pkg, resource, hash := catalog.PackageVersion, catalog.ResourceVersion, reviewedDXT
	if scenario == "package-only" {
		pkg = "4.0.65"
	}
	if scenario == "upgrade" || scenario == "goods-change" {
		pkg, resource, hash = "4.0.65", "0.16.877", strings.Repeat("ab", 20)
		if scenario == "goods-change" {
			hash = strings.Repeat("dc", 20)
		}
	}
	bundles := fixtureBundles(scenario, resource)
	g.connector = localConnector(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.public[r.URL.Path]++
		n := g.public[r.URL.Path]
		g.mu.Unlock()
		if data, ok := bundles[r.URL.Path]; ok {
			w.Write(data)
			return
		}
		switch r.URL.Path {
		case "/assetbundles/DXT/bundle_hash.txt":
			if scenario == "bad-hash" {
				fmt.Fprint(w, strings.Repeat("z", 40))
				return
			}
			if scenario == "rolling" && n > 1 {
				fmt.Fprintln(w, strings.Repeat("cc", 20))
				return
			}
			fmt.Fprintln(w, hash)
		case "/1/index.html":
			if scenario == "redirect" {
				http.Redirect(w, r, "/forbidden", 302)
				return
			}
			if scenario == "version" {
				fmt.Fprint(w, `productVersion: "0.0.1"`)
				return
			}
			fmt.Fprintf(w, `productVersion: "%s"`, pkg)
		case "/1/version.json":
			fmt.Fprint(w, `{"version":"1.2.3.w"}`)
		case "/1/resversion1.2.3.w.json":
			fmt.Fprint(w, `{"res":{"config.json":{"prefix":"v1.2.2.w"}}}`)
		case "/1/v1.2.2.w/config.json":
			if scenario == "routers" {
				fmt.Fprint(w, `{"ip":[{"name":"player","gateways":[{"url":"https://game.maj-soul.com"},{"url":"https://invalid.example.test"},{"url":"https://router.maj-soul.com"}]}]}`)
				return
			}
			if scenario == "untrusted" {
				fmt.Fprint(w, `{"ip":[{"name":"player","gateways":[{"url":"https://maj-soul.com.example.test"}]}]}`)
				return
			}
			fmt.Fprint(w, `{"ip":[{"name":"player","gateways":[{"url":"https://router.maj-soul.com"}]}]}`)
		case "/api/clientgate/routes":
			if scenario == "routers" && r.Host == "game.maj-soul.com" {
				w.WriteHeader(503)
				return
			}
			if r.Host != "router.maj-soul.com" || r.URL.Query().Get("version") != "1.2.3.w" || r.URL.Query().Get("lang") != "chst" || r.URL.Query().Get("platform") != "Web" {
				t.Error("bad routing request")
				w.WriteHeader(400)
				return
			}
			switch scenario {
			case "missing":
				w.WriteHeader(http.StatusNotFound)
				return
			case "gone":
				w.WriteHeader(http.StatusGone)
				return
			case "limited":
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			if scenario == "maintenance" {
				fmt.Fprint(w, `{"data":{"maintenance":[{}]}}`)
				return
			}
			if scenario == "attempt-limit" {
				fmt.Fprint(w, `{"data":{"routes":[
					{"ssl":true,"state":"normal","id":"one","domain":"a.maj-soul.com"},
					{"ssl":true,"state":"normal","id":"two","domain":"b.maj-soul.com"},
					{"ssl":true,"state":"idle","id":"three","domain":"c.maj-soul.com"},
					{"ssl":true,"state":"idle","id":"four","domain":"d.maj-soul.com"}]}}`)
				return
			}
			if strings.HasPrefix(scenario, "multi-") {
				fmt.Fprint(w, `{"data":{"routes":[
					{"ssl":true,"state":"normal","id":"bad","domain":"user@game.maj-soul.com"},
					{"ssl":true,"state":"idle","id":"failed","domain":"game.maj-soul.com"},
					{"ssl":true,"state":"idle","id":"duplicate","domain":"game.maj-soul.com:443"},
					{"ssl":true,"state":"normal","id":"test-route","domain":"test.maj-soul.com"}]}}`)
				return
			}
			domain := "test.maj-soul.com"
			if scenario == "port" {
				domain += ":1234"
			}
			if scenario == "user" {
				domain = "other@" + domain
			}
			if scenario == "path" {
				domain += "/foo"
			}
			fmt.Fprintf(w, `{"data":{"routes":[{"ssl":true,"state":"normal","id":"test-route","domain":%q}]}}`, domain)
		case "/gateway":
			if r.Host == "game.maj-soul.com" {
				switch scenario {
				case "multi-429":
					w.WriteHeader(429)
				case "multi-403":
					w.WriteHeader(403)
				case "multi-stall":
					<-r.Context().Done()
				case "multi-rejected", "multi-dropped":
					up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
					ws, err := up.Upgrade(w, r, nil)
					if err != nil {
						t.Error(err)
						return
					}
					g.serveSocket(ws, func(req *request) bool {
						if req.method != catalog.RequestConnection {
							t.Error("submitted login to failed route")
						}
						if scenario == "multi-rejected" {
							req.reply(&wire.ResRequestConnection{Result: 2})
						} else {
							ws.Close()
						}
						return true
					})
				default:
					w.WriteHeader(503)
				}
				return
			}
			up := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == origin && r.Host == "test.maj-soul.com" }}
			ws, err := up.Upgrade(w, r, nil)
			if err != nil {
				t.Errorf("upgrade: %v", err)
				return
			}
			g.serveSocket(ws, script)
		default:
			t.Errorf("unexpected test path %q", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	return g
}

func fixtureCredentials(t *testing.T) Credentials {
	t.Helper()
	cred, err := NewCredentials("user@example.test", []byte("offline"))
	if err != nil {
		t.Fatal(err)
	}
	return cred
}

func (g *fakeGateway) login(t *testing.T) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := g.connector.login(ctx, fixtureCredentials(t), LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
